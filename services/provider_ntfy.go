package services

import (
	"context"
	"net/http"
)

const ntfyAPIBaseURL = "https://ntfy.sh"

// ntfyExecutor implements the ntfy account and publish actions.
type ntfyExecutor struct {
	client  *http.Client
	baseURL string
}

func newNtfyExecutor() *ntfyExecutor {
	return &ntfyExecutor{client: http.DefaultClient, baseURL: ntfyAPIBaseURL}
}

func (e *ntfyExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "ntfy", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providerCall{Method: http.MethodGet, URL: e.baseURL + "/v1/account"}
	switch req.ActionID {
	case "ntfy.get_account":
	case "ntfy.publish_message":
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/"
		call.Body = ntfyPublishBody(req.Input)
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}

	raw, status, err := doProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}

	payload, err := providerJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providerStatusError(status, "ntfy returned invalid JSON.")
		}

		return nil, runtimeErr(ErrProviderRequest, "ntfy returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, ntfyErrorMessage(payload, raw, status))
	}

	if req.ActionID == "ntfy.get_account" {
		return ntfyAccount(payload)
	}

	return ntfyMessage(payload)
}

// QueryIdentity resolves the ntfy account of an access token. A token ntfy
// rejects is ErrCredentialInvalid; anything else stays a transient failure.
func (e *ntfyExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, err := resolveAPIKey(credential, "ntfy", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/v1/account",
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return "", err
	}
	payload, parseErr := providerJSONValue(raw)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", runtimeErr(ErrCredentialInvalid, "ntfy rejected the access token: %s", ntfyErrorMessage(payload, raw, status))
	}
	if status < 200 || status >= 300 {
		return "", providerStatusError(status, ntfyErrorMessage(payload, raw, status))
	}
	if parseErr != nil {
		return "", runtimeErr(ErrProviderRequest, "ntfy returned invalid JSON.")
	}
	account, ok := payload.(map[string]any)
	if !ok {
		return "", runtimeErr(ErrProviderRequest, "ntfy account response was not a JSON object.")
	}
	if identity, ok := providerIdentity(account, "username", "id", "email"); ok {
		return identity, nil
	}

	return "", runtimeErr(ErrProviderRequest, "ntfy returned an account without a username.")
}

func ntfyPublishBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, field := range []string{
		"topic", "message", "sequence_id", "title", "click", "attach", "icon", "filename",
		"email", "call", "delay", "cache", "firebase",
	} {
		if value, ok := input[field].(string); ok && value != "" {
			body[field] = value
		}
	}
	if value, ok := input["priority"].(float64); ok {
		body["priority"] = value
	}
	if tags, ok := input["tags"].([]any); ok {
		body["tags"] = tags
	}
	if markdown, ok := input["markdown"].(bool); ok {
		body["markdown"] = markdown
	}

	return body
}

func ntfyAccount(payload any) (map[string]any, error) {
	account, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "ntfy account response was not a JSON object.")
	}

	out := map[string]any{"raw": account}
	ntfyCopyString(out, account, "username")
	ntfyCopyString(out, account, "role")
	ntfyCopyString(out, account, "sync_topic")
	ntfyCopyString(out, account, "language")
	ntfyCopyString(out, account, "date_format")
	ntfyCopyString(out, account, "time_format")
	ntfyCopyRecords(out, account, "tier")
	ntfyCopyRecords(out, account, "limits")
	ntfyCopyRecords(out, account, "stats")
	if provisioned, ok := account["provisioned"].(bool); ok {
		out["provisioned"] = provisioned
	}

	return out, nil
}

func ntfyMessage(payload any) (map[string]any, error) {
	message, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "ntfy publish response was not a JSON object.")
	}

	out := map[string]any{"raw": message}
	ntfyCopyString(out, message, "id")
	ntfyCopyString(out, message, "sequence_id")
	ntfyCopyString(out, message, "event")
	ntfyCopyString(out, message, "topic")
	ntfyCopyString(out, message, "title")
	ntfyCopyString(out, message, "message")
	ntfyCopyString(out, message, "click")
	ntfyCopyString(out, message, "icon")
	ntfyCopyString(out, message, "content_type")
	for _, field := range []string{"time", "expires", "priority"} {
		if value, ok := message[field].(float64); ok {
			out[field] = value
		}
	}
	if tags, ok := message["tags"].([]any); ok {
		out["tags"] = tags
	}
	ntfyCopyRecords(out, message, "attachment")

	return out, nil
}

func ntfyCopyString(out, source map[string]any, field string) {
	if value, ok := source[field].(string); ok && value != "" {
		out[field] = value
	}
}

func ntfyCopyRecords(out, source map[string]any, field string) {
	if value, ok := source[field].(map[string]any); ok {
		out[field] = value
	}
}

func ntfyErrorMessage(payload any, raw []byte, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"error", "message", "detail"} {
			if message, ok := record[field].(string); ok && message != "" {
				return message
			}
		}
	}
	if text := string(raw); text != "" {
		return text
	}

	return "ntfy request failed with status " + http.StatusText(status)
}
