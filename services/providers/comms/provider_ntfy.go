package comms

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const ntfyAPIBaseURL = "https://ntfy.sh"

// ntfyExecutor implements the ntfy account and publish actions.
type ntfyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNtfyExecutor() *ntfyExecutor {
	return &ntfyExecutor{client: http.DefaultClient, baseURL: ntfyAPIBaseURL}
}

func (e *ntfyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ntfy", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/v1/account"}
	switch req.ActionID {
	case "ntfy.get_account":
	case "ntfy.publish_message":
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/"
		call.Body = ntfyPublishBody(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "ntfy returned invalid JSON.")
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "ntfy returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, ntfyErrorMessage(payload, raw, status))
	}

	if req.ActionID == "ntfy.get_account" {
		return ntfyAccount(payload)
	}

	return ntfyMessage(payload)
}

// NtfyIdentitySpec declares ntfy's identity query; IdentityRunner owns the
// auth, call, classify, parse, extract and redact flow.
var NtfyIdentitySpec = credentials.IdentitySpec{
	Label:           "ntfy",
	Path:            "/v1/account",
	Injection:       providers.APIKeyHeader("Authorization", "Bearer "),
	ErrorMessage:    ntfyIdentityErrorMessage,
	IdentityFields:  []string{"username", "id", "email"},
	InvalidResponse: "ntfy account response was not a JSON object.",
	MissingIdentity: "ntfy returned an account without a username.",
}

// QueryIdentity resolves the ntfy account of an access token. A token ntfy
// rejects is contract.ErrCredentialInvalid; anything else stays a transient failure.
func (e *ntfyExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client, e.baseURL, NtfyIdentitySpec).QueryIdentity(ctx, credential)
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
		return nil, contract.Errorf(contract.ErrProviderRequest, "ntfy account response was not a JSON object.")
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
		return nil, contract.Errorf(contract.ErrProviderRequest, "ntfy publish response was not a JSON object.")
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
	if message := ntfyPayloadMessage(payload, raw); message != "" {
		return message
	}

	return "ntfy request failed with status " + http.StatusText(status)
}

func ntfyIdentityErrorMessage(raw []byte) string {
	payload, _ := providers.ProviderJSONValue(raw)

	return ntfyPayloadMessage(payload, raw)
}

func ntfyPayloadMessage(payload any, raw []byte) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"error", "message", "detail"} {
			if message, ok := record[field].(string); ok && message != "" {
				return message
			}
		}
	}

	return string(raw)
}
