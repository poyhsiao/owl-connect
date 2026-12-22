package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const reversecontactAPIBaseURL = "https://api.reversecontact.com"

// reversecontactExecutor implements the Reverse Contact enrichment actions.
type reversecontactExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReversecontactExecutor() *reversecontactExecutor {
	return &reversecontactExecutor{client: http.DefaultClient, baseURL: reversecontactAPIBaseURL}
}

func (e *reversecontactExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Reverse Contact", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	body := map[string]any{}
	for key, value := range req.Input {
		body[key] = value
	}
	switch req.ActionID {
	case "reversecontact.enrich_person":
		path = "/v2/enrich/persons"
		hasIdentifier := false
		for _, field := range []string{"email", "firstName", "lastName", "companyDomain", "companyName"} {
			if value, ok := req.Input[field].(string); ok {
				trimmed := strings.TrimSpace(value)
				if trimmed != "" {
					body[field] = trimmed
					hasIdentifier = true
				}
			}
		}
		if !hasIdentifier {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of email, firstName, lastName, companyDomain, or companyName is required.")
		}
	case "reversecontact.enrich_company":
		path = "/v2/enrich/companies"
		if domain, ok := body["domain"].(string); ok {
			body["domain"] = strings.TrimSpace(domain)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := reversecontactPayload(raw)
	if status < 200 || status >= 300 {
		message := reversecontactMessage(payload)
		switch {
		case status == http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(status, message)
		case status >= 400 && status < 500:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	return payload, nil
}

func reversecontactPayload(raw []byte) any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return map[string]any{"message": string(raw)}
	}

	return value
}

func reversecontactMessage(payload any) string {
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["message"].(string); ok {
			return message
		}
		if message, ok := record["error"].(string); ok {
			return message
		}
		if nested, ok := record["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok {
				return message
			}
			if code, ok := nested["code"].(string); ok {
				return code
			}
		}
	}

	return "reversecontact request failed"
}
