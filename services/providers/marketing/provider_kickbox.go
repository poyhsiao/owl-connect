package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	kickboxBaseURL    = "https://api.kickbox.com"
	kickboxOpenAPIURL = "https://open.kickbox.com"
)

type kickboxExecutor struct {
	client     *http.Client
	baseURL    string
	openAPIURL string
}

func NewKickboxExecutor() *kickboxExecutor {
	return &kickboxExecutor{client: http.DefaultClient, baseURL: kickboxBaseURL, openAPIURL: kickboxOpenAPIURL}
}

func (e *kickboxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "kickbox.verify_email":
		auth, err := providers.ResolveAPIKey(req.Credentials, "Kickbox", providers.APIKeyQuery("apikey"))
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set(auth.QueryName, auth.QueryValue)
		query.Set("email", email)

		return e.call(ctx, e.baseURL+"/v2/verify?"+query.Encode(), auth.QueryValue)
	case "kickbox.check_disposable_email":
		value, err := providers.ProviderInputString(req.Input, "domain_or_email")
		if err != nil {
			return nil, err
		}

		return e.call(ctx, e.openAPIURL+"/v1/disposable/"+url.PathEscape(value), "")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *kickboxExecutor) call(ctx context.Context, endpoint, apiKey string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: endpoint})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}

	if status < 200 || status >= 300 {
		message := kickboxErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "Kickbox request failed"
		}
		message = providers.ProviderRedactKey(message, apiKey)
		switch {
		case status == http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		case status == http.StatusBadRequest:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kickbox response was not a JSON object.")
	}

	return record, nil
}

func kickboxErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "reason", "code"} {
		if value, ok := object[field].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}
