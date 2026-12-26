package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const exploriumBaseURL = "https://api.explorium.ai/v1"

type exploriumExecutor struct {
	client  *http.Client
	baseURL string
}

func NewExploriumExecutor() *exploriumExecutor {
	return &exploriumExecutor{client: http.DefaultClient, baseURL: exploriumBaseURL}
}

var exploriumActions = map[string]string{
	"explorium.autocomplete_businesses": "/businesses/autocomplete",
	"explorium.enrich_firmographics":    "/businesses/firmographics/bulk_enrich",
	"explorium.enrich_technographics":   "/businesses/technographics/bulk_enrich",
	"explorium.match_businesses":        "/businesses/match",
}

func (e *exploriumExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := exploriumActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Explorium", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodPost
	query := url.Values{}
	var body any = req.Input
	autocomplete := req.ActionID == "explorium.autocomplete_businesses"
	if autocomplete {
		method = http.MethodGet
		body = nil
		field, err := providers.ProviderInputString(req.Input, "field")
		if err != nil {
			return nil, err
		}
		query.Set("field", field)
		if value := providers.ProviderOptionalString(req.Input, "query"); value != "" {
			query.Set("query", value)
		}
	} else {
		field := "business_ids"
		if req.ActionID == "explorium.match_businesses" {
			field = "businesses_to_match"
		}
		items, ok := req.Input[field].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", field)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, exploriumErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Explorium returned invalid JSON."), secret)
	}
	if autocomplete {
		items, _ := value.([]any)
		if items == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Explorium autocomplete response must be an array.")
		}
		return map[string]any{"items": items}, nil
	}
	if value == nil {
		return map[string]any{}, nil
	}
	return value, nil
}

func exploriumErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	if detail, ok := object["detail"].(string); ok && detail != "" {
		return detail
	}
	if details, ok := object["detail"].([]any); ok {
		messages := make([]string, 0, len(details))
		for _, item := range details {
			if entry, ok := item.(map[string]any); ok {
				if message := providers.ProviderOptionalString(entry, "msg"); message != "" {
					messages = append(messages, message)
				}
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	if code := providers.ProviderOptionalString(object, "code"); code != "" {
		if message := providers.ProviderOptionalString(object, "message"); message != "" {
			return code + ": " + message
		}
	}
	for _, key := range []string{"message", "error"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
