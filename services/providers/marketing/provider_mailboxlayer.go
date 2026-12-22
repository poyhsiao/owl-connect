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

const mailboxlayerBaseURL = "https://apilayer.net/api"

type mailboxlayerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailboxlayerExecutor() *mailboxlayerExecutor {
	return &mailboxlayerExecutor{client: http.DefaultClient, baseURL: mailboxlayerBaseURL}
}

func (e *mailboxlayerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "mailboxlayer.check_email" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Mailboxlayer", providers.APIKeyQuery("access_key"))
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
	for _, flag := range []string{"smtp", "format", "mx", "free", "role", "catch_all", "disposable"} {
		value, ok := req.Input[flag].(bool)
		if !ok {
			continue
		}
		if value {
			query.Set(flag, "1")
		} else {
			query.Set(flag, "0")
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/check?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	payload := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			message := mailboxlayerHTTPMessage(status, string(raw), "invalid JSON response")
			if status == http.StatusTooManyRequests {
				return nil, providers.ProviderStatusError(http.StatusTooManyRequests, providers.ProviderRedactKey(message, auth.QueryValue))
			}
			return nil, providers.ProviderStatusError(http.StatusBadGateway, providers.ProviderRedactKey(message, auth.QueryValue))
		}
	}

	if errorObject, ok := payload["error"].(map[string]any); ok {
		if success, ok := payload["success"].(bool); ok && !success {
			code, _ := errorObject["code"].(float64)
			message, _ := errorObject["info"].(string)
			if message == "" {
				message, _ = errorObject["type"].(string)
			}
			if message == "" {
				message, _ = errorObject["message"].(string)
			}
			if message == "" {
				message = "Mailboxlayer request failed"
			}
			message = providers.ProviderRedactKey(message, auth.QueryValue)
			switch int(code) {
			case 101, 210, 211:
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
			case 104, 106:
				return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
			default:
				return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
			}
		}
	}

	if status < 200 || status >= 300 {
		message := mailboxlayerHTTPMessage(status, string(raw), "")
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, providers.ProviderRedactKey(message, auth.QueryValue))
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.QueryValue))
	}

	return payload, nil
}

func mailboxlayerHTTPMessage(status int, raw string, detail string) string {
	parts := []string{"Mailboxlayer request failed with " + http.StatusText(status)}
	if detail != "" {
		parts = append(parts, detail)
	}
	if snippet := strings.TrimSpace(raw); snippet != "" {
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		parts = append(parts, "body: "+snippet)
	}

	return strings.Join(parts, "; ")
}
