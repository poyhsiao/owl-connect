package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const coderabbitAPIBaseURL = "https://api.coderabbit.ai"

// CoderabbitExecutor implements CodeRabbit user, seat, role, metric and audit actions.
type CoderabbitExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoderabbitExecutor() *CoderabbitExecutor {
	return &CoderabbitExecutor{client: http.DefaultClient, baseURL: coderabbitAPIBaseURL}
}

func (e *CoderabbitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var method, path string
	var query url.Values
	var body map[string]any

	switch req.ActionID {
	case "coderabbit.list_users":
		method, path = http.MethodGet, "/v1/users"
		query = coderabbitQuery(map[string]any{
			"seat_filter": req.Input["seatFilter"], "role_filter": req.Input["roleFilter"],
			"limit": req.Input["limit"], "cursor": req.Input["cursor"],
		})
	case "coderabbit.manage_seats":
		method, path = http.MethodPost, "/v1/users/seats"
		body = map[string]any{"action": req.Input["action"], "user_ids": req.Input["userIds"]}
	case "coderabbit.get_seat_assignment_mode":
		method, path = http.MethodGet, "/v1/users/seats/assignment"
	case "coderabbit.update_seat_assignment_mode":
		method, path = http.MethodPost, "/v1/users/seats/assignment"
		body = map[string]any{"mode": req.Input["mode"]}
	case "coderabbit.change_roles":
		method, path = http.MethodPost, "/v1/users/roles"
		body = map[string]any{"role": req.Input["role"], "user_ids": req.Input["userIds"]}
	case "coderabbit.get_review_metrics":
		method, path = http.MethodGet, "/v1/metrics/reviews"
		query = coderabbitQuery(map[string]any{
			"start_date": req.Input["startDate"], "end_date": req.Input["endDate"],
			"organization_ids": coderabbitJoin(req.Input["organizationIds"]),
			"repository_ids":   coderabbitJoin(req.Input["repositoryIds"]),
			"user_ids":         coderabbitJoin(req.Input["userIds"]),
			"limit":            req.Input["limit"], "cursor": req.Input["cursor"],
		})
	case "coderabbit.list_audit_logs":
		method, path = http.MethodGet, "/v1/audit-logs"
		query = coderabbitQuery(map[string]any{
			"search": req.Input["search"], "actions": coderabbitJoin(req.Input["actions"]),
			"resource_types": coderabbitJoin(req.Input["resourceTypes"]),
			"date_from":      req.Input["dateFrom"], "date_to": req.Input["dateTo"],
			"page": req.Input["page"], "page_size": req.Input["pageSize"],
		})
	case "coderabbit.list_roles":
		method, path = http.MethodGet, "/v1/roles"
		query = coderabbitQuery(map[string]any{
			"org_id": req.Input["orgId"], "role_type": req.Input["roleType"],
			"include_permissions": req.Input["includePermissions"], "include_user_count": req.Input["includeUserCount"],
		})
	case "coderabbit.get_role", "coderabbit.update_role", "coderabbit.delete_role":
		roleID, err := providers.ProviderInputString(req.Input, "roleId")
		if err != nil {
			return nil, err
		}
		path = "/v1/roles/" + providers.JSEncode(roleID)
		switch req.ActionID {
		case "coderabbit.get_role":
			method = http.MethodGet
			query = coderabbitQuery(map[string]any{
				"org_id":              req.Input["orgId"],
				"include_permissions": req.Input["includePermissions"],
				"include_user_count":  req.Input["includeUserCount"],
			})
		case "coderabbit.update_role":
			method = http.MethodPatch
			body = coderabbitRoleBody(req.Input)
		case "coderabbit.delete_role":
			method = http.MethodDelete
			query = coderabbitQuery(map[string]any{"org_id": req.Input["orgId"]})
		}
	case "coderabbit.create_role":
		method, path = http.MethodPost, "/v1/roles"
		body = coderabbitRoleBody(req.Input)
	case "coderabbit.list_role_permissions":
		method, path = http.MethodGet, "/v1/roles/permissions"
		query = coderabbitQuery(map[string]any{"org_id": req.Input["orgId"]})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CodeRabbit", providers.APIKeyHeader("x-coderabbitai-api-key", ""))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "CodeRabbit", providers.JSONAPIRequest{
		Method:             method,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		Body:               body,
		ErrorMessageFields: []string{"error", "message", "errors"},
	})
	if err != nil {
		return nil, err
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CodeRabbit returned a non-object JSON response.")
	}
	switch req.ActionID {
	case "coderabbit.list_users":
		out := map[string]any{
			"seatsPurchased":     record["seats_purchased"],
			"seatsAssigned":      record["seats_assigned"],
			"seatAssignmentMode": providers.ProviderNullableString(record["seat_assignment_mode"]),
			"users":              coderabbitArray(record["users"]),
			"nextCursor":         providers.ProviderNullableString(record["next_cursor"]),
			"raw":                record,
		}
		return out, nil
	case "coderabbit.get_review_metrics":
		return map[string]any{
			"data":       coderabbitArray(record["data"]),
			"nextCursor": providers.ProviderNullableString(record["next_cursor"]),
			"raw":        record,
		}, nil
	case "coderabbit.list_audit_logs":
		return map[string]any{
			"data":          coderabbitArray(record["data"]),
			"pagination":    providers.ProviderNullableObject(record["pagination"]),
			"filterOptions": providers.ProviderNullableObject(record["filter_options"]),
			"raw":           record,
		}, nil
	case "coderabbit.list_roles":
		roles, ok := record["roles"].([]any)
		if !ok {
			roles, ok = record["data"].([]any)
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CodeRabbit returned an invalid roles payload.")
		}
		return map[string]any{"roles": roles, "raw": record}, nil
	case "coderabbit.get_role", "coderabbit.create_role", "coderabbit.update_role":
		return map[string]any{"role": record, "raw": record}, nil
	case "coderabbit.delete_role":
		return map[string]any{"deleted": true}, nil
	case "coderabbit.list_role_permissions":
		return map[string]any{
			"resourceIds": coderabbitStrings(record["resource_ids"]),
			"accessTypes": coderabbitStrings(record["access_types"]),
			"raw":         record,
		}, nil
	default:
		return record, nil
	}
}

func coderabbitQuery(values map[string]any) url.Values {
	query := url.Values{}
	for key, value := range values {
		if value == nil || value == "" {
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}

	return query
}

func coderabbitJoin(value any) string {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, providers.ProviderStringValue(item))
	}

	return strings.Join(parts, ",")
}

func coderabbitRoleBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, name := range []string{"orgId", "name", "description", "duplicateFrom", "permissions"} {
		if value, ok := input[name]; ok && value != nil {
			body[name] = value
		}
	}
	if value, ok := input["isDefault"].(bool); ok {
		body["is_default"] = value
	}
	return body
}

func coderabbitArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func coderabbitStrings(value any) []string {
	items := coderabbitArray(value)
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, providers.ProviderStringValue(item))
	}

	return out
}
