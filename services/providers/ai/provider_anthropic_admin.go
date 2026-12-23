package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	anthropicAdminBaseURL    = "https://api.anthropic.com"
	anthropicAdminAPIVersion = "2023-06-01"
	anthropicAdminMePath     = "/v1/organizations/me"
)

type anthropicAdminExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAnthropicAdminExecutor() *anthropicAdminExecutor {
	return &anthropicAdminExecutor{client: http.DefaultClient, baseURL: anthropicAdminBaseURL}
}

func (e *anthropicAdminExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "anthropic_admin.get_organization", "anthropic_admin.list_users", "anthropic_admin.list_workspaces",
		"anthropic_admin.list_api_keys", "anthropic_admin.list_workspace_members", "anthropic_admin.list_invites":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Anthropic Admin", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"anthropic-version": anthropicAdminAPIVersion,
		"x-api-key":         auth.HeaderValue,
	}

	var path string
	switch req.ActionID {
	case "anthropic_admin.get_organization":
		path = anthropicAdminMePath
	case "anthropic_admin.list_users":
		path, err = anthropicAdminQueryPath("/v1/organizations/users", req.Input)
	case "anthropic_admin.list_workspaces":
		path, err = anthropicAdminQueryPath("/v1/organizations/workspaces", req.Input)
	case "anthropic_admin.list_api_keys":
		path, err = anthropicAdminQueryPath("/v1/organizations/api_keys", req.Input)
	case "anthropic_admin.list_workspace_members":
		path, err = anthropicAdminWorkspaceMembersPath(req.Input)
	default:
		path, err = anthropicAdminQueryPath("/v1/organizations/invites", req.Input)
	}
	if err != nil {
		return nil, err
	}

	return e.request(ctx, auth.HeaderValue, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: headers,
	})
}

func anthropicAdminWorkspaceMembersPath(input map[string]any) (string, error) {
	workspaceID, err := providers.ProviderInputString(input, "workspace_id")
	if err != nil {
		return "", err
	}
	queryInput := make(map[string]any, len(input))
	for name, value := range input {
		if name != "workspace_id" {
			queryInput[name] = value
		}
	}

	return anthropicAdminQueryPath("/v1/organizations/workspaces/"+url.PathEscape(workspaceID)+"/members", queryInput)
}

func anthropicAdminQueryPath(path string, input map[string]any) (string, error) {
	query := url.Values{}
	for _, name := range []string{"workspace_id", "before_id", "after_id"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return "", err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if encoded := query.Encode(); encoded != "" {
		return path + "?" + encoded, nil
	}

	return path, nil
}

func (e *anthropicAdminExecutor) request(ctx context.Context, secret string, call providers.ProviderCall) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(anthropicAdminErrorMessage(raw, status), secret)
		return nil, providers.ProviderStatusError(status, message)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Anthropic Admin returned malformed JSON.")
	}

	return payload, nil
}

func anthropicAdminErrorMessage(raw []byte, status int) string {
	var payload any
	if err := json.Unmarshal(raw, &payload); err == nil {
		if record, ok := payload.(map[string]any); ok {
			if nested, ok := record["error"].(map[string]any); ok {
				if message, ok := nested["message"].(string); ok && message != "" {
					return message
				}
			}
			if message, ok := record["message"].(string); ok && message != "" {
				return message
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return fmt.Sprintf("Anthropic Admin request failed with %d", status)
}
