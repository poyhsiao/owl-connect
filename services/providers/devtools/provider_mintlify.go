package devtools

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mintlifyAPIBaseURL = "https://api.mintlify.com/v1"

type mintlifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMintlifyExecutor() *mintlifyExecutor {
	return &mintlifyExecutor{client: http.DefaultClient, baseURL: mintlifyAPIBaseURL}
}

func (e *mintlifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mintlify", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body map[string]any
	switch req.ActionID {
	case "mintlify.trigger_deployment":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/project/update/"+providers.JSEncode(projectID)
	case "mintlify.trigger_preview_deployment":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/project/preview/"+providers.JSEncode(projectID)
		if branch := providers.ProviderOptionalString(req.Input, "branch"); branch != "" {
			body = map[string]any{"branch": branch}
		}
	case "mintlify.get_deployment_status":
		statusID, err := providers.ProviderInputString(req.Input, "statusId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/project/update-status/"+providers.JSEncode(statusID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mintlifyErrorMessage(payload, status)), secret)
	}

	return payload, nil
}

func mintlifyErrorMessage(payload any, status int) string {
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if value, ok := object[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
		if nested, ok := object["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}

	return ""
}
