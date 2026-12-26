package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mailblusterDefaultBaseURL = "https://api.mailbluster.com"

// mailblusterExecutor implements the MailBluster lead and field actions.
type mailblusterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailblusterExecutor() *mailblusterExecutor {
	return &mailblusterExecutor{client: http.DefaultClient, baseURL: mailblusterDefaultBaseURL}
}

func (e *mailblusterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MailBluster", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "mailbluster.list_fields":
		method, path = http.MethodGet, "/api/fields"
	case "mailbluster.create_lead":
		if _, err := providers.ProviderInputString(req.Input, "email"); err != nil {
			return nil, err
		}
		if _, ok := req.Input["subscribed"].(bool); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "subscribed must be a boolean.")
		}
		method, path = http.MethodPost, "/api/leads"
		body = mailblusterLeadBody(req.Input, []string{
			"firstName", "lastName", "email", "timezone", "ipAddress", "subscribed",
			"fields", "meta", "tags", "doubleOptIn", "overrideExisting",
		})
	case "mailbluster.get_lead", "mailbluster.update_lead", "mailbluster.delete_lead":
		hash, err := providers.ProviderInputString(req.Input, "lead_hash")
		if err != nil {
			return nil, err
		}
		path = "/api/leads/" + providers.JSEncode(hash)
		switch req.ActionID {
		case "mailbluster.get_lead":
			method = http.MethodGet
		case "mailbluster.delete_lead":
			method = http.MethodDelete
		default:
			method = http.MethodPut
			body = mailblusterLeadBody(req.Input, []string{
				"firstName", "lastName", "email", "timezone", "ipAddress", "subscribed",
				"fields", "meta", "tags", "addTags", "removeTags",
			})
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mailblusterErrorMessage(raw, status)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MailBluster returned an invalid JSON object.")
	}

	return value, nil
}

func mailblusterLeadBody(input map[string]any, keys []string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}

	return out
}

func mailblusterErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "MailBluster")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	if text := providers.ProviderStringOrEmpty(object["message"]); text != "" {
		return text
	}
	if text := providers.ProviderStringOrEmpty(object["error"]); text != "" {
		return text
	}
	if nested, ok := object["error"].(map[string]any); ok {
		return providers.ProviderStringOrEmpty(nested["message"])
	}

	return http.StatusText(status)
}
