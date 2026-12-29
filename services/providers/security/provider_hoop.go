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

const hoopDefaultBaseURL = "https://use.hoop.dev/api"

type hoopExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHoopExecutor() *hoopExecutor {
	return &hoopExecutor{client: http.DefaultClient, baseURL: hoopDefaultBaseURL}
}

func (e *hoopExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hoop", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "hoop.")
	query := url.Values{}
	var path string
	switch action {
	case "get_current_user":
		path = "/userinfo"
	case "list_connections":
		path = "/connections"
		for inputKey, upstream := range map[string]string{
			"agentId": "agent_id", "tags": "tags", "tagSelector": "tag_selector", "search": "search",
			"type": "type", "subtype": "subtype", "managedBy": "managed_by", "resourceName": "resource_name",
			"attribute": "attribute", "connectionIds": "connection_ids",
		} {
			providers.SetQueryString(query, upstream, providers.ProviderOptionalString(req.Input, inputKey))
		}
		for _, inputKey := range []string{"pageSize", "page"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, inputKey); err != nil {
				return nil, err
			} else if ok {
				upstream := map[string]string{"pageSize": "page_size", "page": "page"}[inputKey]
				query.Set(upstream, strconv.Itoa(value))
			}
		}
	case "list_sessions":
		path = "/sessions"
		for inputKey, upstream := range map[string]string{
			"user": "user", "connectionName": "connection", "type": "type",
			"reviewApprover": "review.approver", "reviewStatus": "review.status",
			"correlationId": "correlation_id", "jiraIssueKey": "jira_issue_key",
			"startDate": "start_date", "endDate": "end_date",
		} {
			providers.SetQueryString(query, upstream, providers.ProviderOptionalString(req.Input, inputKey))
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(value))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "Hoop", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
	})
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hoop response must be an object.")
	}

	switch action {
	case "get_current_user":
		subject := hoopString(object, "subject", "sub")
		if subject == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Hoop userinfo response.")
		}
		return map[string]any{"user": map[string]any{
			"subject": subject, "email": hoopNullableString(object, "email"),
			"name": hoopNullableString(object, "name"), "groups": object["groups"], "raw": object,
		}}, nil
	case "list_connections", "list_sessions":
		key := "connections"
		if action == "list_sessions" {
			key = "sessions"
		}
		items := object
		if models, ok := object["data"].([]any); ok {
			items = map[string]any{"data": models}
		} else if models, ok := object[key].([]any); ok {
			items = map[string]any{"data": models}
		}
		models, ok := items["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Hoop %s response.", key)
		}
		return map[string]any{key: models, "raw": object}, nil
	default:
		return payload, nil
	}
}

func hoopString(object map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := object[key].(string); ok {
			return value
		}
	}

	return ""
}

func hoopNullableString(object map[string]any, key string) any {
	if value, ok := object[key].(string); ok && value != "" {
		return value
	}

	return nil
}
