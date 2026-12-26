package security

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	roamSCIMAPIBaseURL        = "https://api.ro.am/scim/v2"
	roamSCIMUserSchema        = "urn:ietf:params:scim:schemas:core:2.0:User"
	roamSCIMGroupSchema       = "urn:ietf:params:scim:schemas:core:2.0:Group"
	roamSCIMPatchSchema       = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	roamSCIMUserRoleExtension = "urn:ro.am:params:scim:schemas:extension:1.0:UserRole"
)

type roamSCIMExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRoamScimExecutor() *roamSCIMExecutor {
	return &roamSCIMExecutor{client: http.DefaultClient, baseURL: roamSCIMAPIBaseURL}
}

type roamSCIMRoute struct {
	method   string
	path     string
	resource string
	kind     string
}

var roamSCIMRoutes = map[string]roamSCIMRoute{
	"roam_scim.get_service_provider_config": {path: "/ServiceProviderConfig", kind: "config"},
	"roam_scim.list_users":                  {path: "/Users", kind: "list", resource: "users"},
	"roam_scim.get_user":                    {path: "/Users", kind: "user"},
	"roam_scim.create_user":                 {method: http.MethodPost, path: "/Users", kind: "user"},
	"roam_scim.replace_user":                {method: http.MethodPut, path: "/Users", kind: "user"},
	"roam_scim.set_user_active":             {method: http.MethodPatch, path: "/Users", kind: "user"},
	"roam_scim.delete_user":                 {method: http.MethodDelete, path: "/Users", kind: "delete"},
	"roam_scim.list_groups":                 {path: "/Groups", kind: "list", resource: "groups"},
	"roam_scim.get_group":                   {path: "/Groups", kind: "group"},
	"roam_scim.create_group":                {method: http.MethodPost, path: "/Groups", kind: "group"},
	"roam_scim.replace_group":               {method: http.MethodPut, path: "/Groups", kind: "group"},
	"roam_scim.update_group_members":        {method: http.MethodPatch, path: "/Groups", kind: "group"},
	"roam_scim.delete_group":                {method: http.MethodDelete, path: "/Groups", kind: "delete"},
}

func (e *roamSCIMExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := roamSCIMRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Roam SCIM", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	var body any
	path := route.path
	if route.kind != "config" && route.kind != "list" && req.ActionID != "roam_scim.create_user" && req.ActionID != "roam_scim.create_group" {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(id)
	}
	switch route.kind {
	case "list":
		if value := providers.ProviderOptionalString(input, "filter"); value != "" {
			query.Set("filter", value)
		}
		for _, key := range []string{"startIndex", "count"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
	case "user":
		switch req.ActionID {
		case "roam_scim.create_user", "roam_scim.replace_user":
			body, err = roamSCIMUserBody(input)
		case "roam_scim.set_user_active":
			active, ok, err := providers.ProviderOptionalBool(input, "active")
			if err != nil || !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "active must be a boolean.")
			}
			body = roamSCIMPatchBody("replace", "active", active)
		}
	case "group":
		switch req.ActionID {
		case "roam_scim.create_group", "roam_scim.replace_group":
			name, err := providers.ProviderInputString(input, "displayName")
			if err != nil {
				return nil, err
			}
			payload := map[string]any{"schemas": []string{roamSCIMGroupSchema}, "displayName": name}
			if ids, ok, err := providers.ProviderOptionalStrings(input, "memberIds"); err != nil {
				return nil, err
			} else if ok {
				payload["members"] = roamSCIMMemberRefs(ids)
			}
			body = payload
		case "roam_scim.update_group_members":
			operation, err := providers.ProviderInputString(input, "operation")
			if err != nil {
				return nil, err
			}
			ids, err := providers.ProviderInputStrings(input, "memberIds")
			if err != nil {
				return nil, err
			}
			body = roamSCIMPatchBody(operation, "members", roamSCIMMemberRefs(ids))
		}
	}

	headers := map[string]string{
		"accept":        "application/scim+json, application/json",
		auth.HeaderName: auth.HeaderValue,
		"content-type":  "application/scim+json",
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: headers,
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict {
			if message == "" {
				message = "Roam SCIM request failed with HTTP " + strconv.Itoa(status) + "."
			}
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Roam SCIM"), secret)
	}
	if route.kind == "delete" {
		id, _ := providers.ProviderInputString(input, "id")
		return map[string]any{"id": id, "archived": true}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "Roam SCIM")
	if err != nil {
		return nil, err
	}
	switch route.kind {
	case "config":
		return map[string]any{"config": payload}, nil
	case "list":
		resources, _ := payload["Resources"].([]any)
		items := make([]map[string]any, 0, len(resources))
		for _, item := range resources {
			record, ok := item.(map[string]any)
			if !ok {
				record = map[string]any{}
			}
			items = append(items, record)
		}
		total, _ := providers.ProviderInteger(payload["totalResults"])
		start, _ := providers.ProviderInteger(payload["startIndex"])
		perPage, _ := providers.ProviderInteger(payload["itemsPerPage"])
		if perPage == 0 {
			perPage = len(items)
		}
		schemas, _ := payload["schemas"].([]any)
		return map[string]any{
			route.resource: items, "totalResults": total, "startIndex": start,
			"itemsPerPage": perPage, "schemas": schemas, "raw": payload,
		}, nil
	case "user":
		return map[string]any{"user": payload}, nil
	default:
		return map[string]any{"group": payload}, nil
	}
}

func roamSCIMUserBody(input map[string]any) (map[string]any, error) {
	email, err := providers.ProviderInputString(input, "email")
	if err != nil {
		return nil, err
	}
	givenName, err := providers.ProviderInputString(input, "givenName")
	if err != nil {
		return nil, err
	}
	familyName, err := providers.ProviderInputString(input, "familyName")
	if err != nil {
		return nil, err
	}
	schemas := []string{roamSCIMUserSchema}
	role := providers.ProviderOptionalString(input, "role")
	if role != "" {
		schemas = append(schemas, roamSCIMUserRoleExtension)
	}
	payload := map[string]any{
		"schemas":  schemas,
		"userName": email,
		"name":     map[string]any{"givenName": givenName, "familyName": familyName},
		"emails":   []map[string]any{{"value": email, "primary": true, "type": "work"}},
	}
	if externalID := providers.ProviderOptionalString(input, "externalId"); externalID != "" {
		payload["externalId"] = externalID
	}
	if active, ok, err := providers.ProviderOptionalBool(input, "active"); err != nil {
		return nil, err
	} else if ok {
		payload["active"] = active
	}
	if role != "" {
		payload[roamSCIMUserRoleExtension] = map[string]any{"role": role}
	}
	return payload, nil
}

func roamSCIMMemberRefs(ids []string) []map[string]string {
	out := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]string{"value": strings.TrimSpace(id)})
	}
	return out
}

func roamSCIMPatchBody(operation, path string, value any) map[string]any {
	return map[string]any{
		"schemas":    []string{roamSCIMPatchSchema},
		"Operations": []map[string]any{{"op": operation, "path": path, "value": value}},
	}
}
