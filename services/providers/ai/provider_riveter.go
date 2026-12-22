package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const riveterAPIBaseURL = "https://api.riveterhq.com/v1"

// riveterExecutor implements the Riveter account and scrape actions.
type riveterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRiveterExecutor() *riveterExecutor {
	return &riveterExecutor{client: http.DefaultClient, baseURL: riveterAPIBaseURL}
}

func (e *riveterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Riveter", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var call providers.ProviderCall
	switch req.ActionID {
	case "riveter.get_account":
		call = providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/account"}
	case "riveter.scrape":
		body := map[string]any{}
		for _, field := range []string{"url", "proxy_country_code", "skip_cache"} {
			if value, exists := req.Input[field]; exists && value != nil {
				body[field] = value
			}
		}
		call = providers.ProviderCall{Method: http.MethodPost, URL: e.baseURL + "/scrape", Body: body}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, riveterErrorMessage(raw, status))
	}

	payload, err := providers.ProviderJSONObject(raw, "Riveter payload")
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Riveter returned invalid JSON.")
	}
	if req.ActionID == "riveter.get_account" {
		return payload, nil
	}

	return riveterNormalizeScrape(payload)
}

// RiveterIdentitySpec declares Riveter's identity query; IdentityRunner owns
// the auth, call, classify, parse, extract and redact flow.
var RiveterIdentitySpec = credentials.IdentitySpec{
	Label:           "Riveter",
	Path:            "/account",
	Injection:       providers.APIKeyHeader("Authorization", "Bearer "),
	ErrorMessage:    riveterIdentityErrorMessage,
	Record:          riveterIdentityRecord,
	IdentityFields:  []string{"uuid", "id", "key", "email", "username"},
	InvalidResponse: "Riveter returned invalid JSON.",
	MissingIdentity: "Riveter returned an account without an id.",
}

// QueryIdentity resolves the Riveter account of an API key. A key Riveter
// rejects is contract.ErrCredentialInvalid; anything else stays a transient failure.
func (e *riveterExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client, e.baseURL, RiveterIdentitySpec).QueryIdentity(ctx, credential)
}

func riveterIdentityRecord(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Riveter returned invalid JSON.")
	}
	account, ok := record["account"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Riveter response is missing account.")
	}

	return account, nil
}

func riveterErrorMessage(raw []byte, status int) string {
	if message := riveterPayloadMessage(raw); message != "" {
		return message
	}

	return "Riveter request failed with status " + http.StatusText(status)
}

func riveterIdentityErrorMessage(raw []byte) string {
	return riveterPayloadMessage(raw)
}

func riveterPayloadMessage(raw []byte) string {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	if record, ok := value.(map[string]any); ok {
		for _, field := range []string{"message", "error", "detail"} {
			if text, ok := record[field].(string); ok && text != "" {
				return text
			}
		}
	}

	return ""
}

func riveterNormalizeScrape(payload map[string]any) (map[string]any, error) {
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Riveter returned invalid data")
	}
	requestStatus, err := riveterString(payload["request_status"], "request_status")
	if err != nil {
		return nil, err
	}
	message, err := riveterString(payload["message"], "message")
	if err != nil {
		return nil, err
	}
	runKey, err := riveterString(payload["run_key"], "run_key")
	if err != nil {
		return nil, err
	}
	scrapeURL, err := riveterString(data["url"], "data.url")
	if err != nil {
		return nil, err
	}
	text, err := riveterString(data["text"], "data.text")
	if err != nil {
		return nil, err
	}
	baseURL, err := riveterString(data["base_url_for_links"], "data.base_url_for_links")
	if err != nil {
		return nil, err
	}
	appLink, err := riveterString(data["riveter_app_link"], "data.riveter_app_link")
	if err != nil {
		return nil, err
	}
	creditUsed, ok, err := providers.ProviderOptionalNumber(data, "credit_used")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Riveter returned invalid data.credit_used")
	}

	normalized := map[string]any{
		"url":                scrapeURL,
		"text":               text,
		"base_url_for_links": baseURL,
		"credit_used":        creditUsed,
		"riveter_app_link":   appLink,
		"raw":                data,
	}
	if statusCode, ok, err := providers.ProviderOptionalNumber(data, "status_code"); err == nil && ok {
		normalized["status_code"] = statusCode
	}
	if possiblyBlocked, ok := data["possibly_blocked"].(bool); ok {
		normalized["possibly_blocked"] = possiblyBlocked
	}

	return map[string]any{
		"request_status": requestStatus,
		"message":        message,
		"run_key":        runKey,
		"data":           normalized,
	}, nil
}

func riveterString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Riveter returned invalid %s", field)
	}

	return text, nil
}
