package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const anrokBaseURL = "https://api.anrok.com"

// anrokExecutor implements the Anrok seller API: every call is a JSON POST and
// the response body is returned as Anrok shaped it.
type anrokExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAnrokExecutor() *anrokExecutor {
	return &anrokExecutor{client: http.DefaultClient, baseURL: anrokBaseURL}
}

func (e *anrokExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Anrok", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "anrok.list_customers":
		body, err := anrokListBody(req.Input, 100)
		if err != nil {
			return nil, err
		}
		return e.call(ctx, "/v1/seller/customers/list", body, auth, secret)
	case "anrok.get_customer":
		customerID, err := anrokRequiredString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, "/v1/seller/customers/id:"+url.PathEscape(customerID)+"/get", map[string]any{}, auth, secret)
		if err != nil {
			return nil, err
		}
		return anrokObject(payload, "Anrok customer response")
	case "anrok.list_transactions":
		if err := anrokRejectCursorAndFilter(req.Input); err != nil {
			return nil, err
		}
		body, err := anrokListBody(req.Input, 20)
		if err != nil {
			return nil, err
		}
		if err := anrokSetFilter(body, req.Input); err != nil {
			return nil, err
		}
		return e.call(ctx, "/v1/seller/transactions/list", body, auth, secret)
	case "anrok.list_filings":
		if err := anrokRejectCursorAndFilter(req.Input); err != nil {
			return nil, err
		}
		body, err := anrokListBody(req.Input, 100)
		if err != nil {
			return nil, err
		}
		if err := anrokSetFilter(body, req.Input); err != nil {
			return nil, err
		}
		return e.call(ctx, "/v1/seller/filings/list", body, auth, secret)
	case "anrok.get_product":
		externalID, err := anrokRequiredString(req.Input, "externalId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, "/v1/seller/products/externalId:"+url.PathEscape(externalID)+"/get", map[string]any{}, auth, secret)
		if err != nil {
			return nil, err
		}
		return anrokObject(payload, "Anrok product response")
	case "anrok.list_product_tax_categories":
		return e.call(ctx, "/v1/seller/productTaxCategories/list", map[string]any{}, auth, secret)
	case "anrok.list_product_mappings":
		integrationID, err := anrokRequiredString(req.Input, "integrationId")
		if err != nil {
			return nil, err
		}
		path := "/v1/seller/integrations/id:" + url.PathEscape(integrationID) + "/productIdMapping/list"
		payload, err := e.call(ctx, path, map[string]any{}, auth, secret)
		if err != nil {
			return nil, err
		}
		mappings, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Anrok product mappings response is invalid.")
		}
		return mappings, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *anrokExecutor) call(ctx context.Context, path string, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + path,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	text := string(raw)
	var payload any
	if strings.TrimSpace(text) != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status < 200 || status >= 300 {
				payload = text
			} else {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Anrok returned invalid JSON.")
			}
		}
	}
	if status < 200 || status >= 300 {
		return nil, anrokStatusError(status, payload, secret)
	}

	return payload, nil
}

func anrokStatusError(status int, payload any, secret string) error {
	message := anrokErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Anrok request failed with status %d", status)
	}
	mapped := status
	if mapped < 400 {
		mapped = http.StatusInternalServerError
	}

	return providers.ProviderRedactError(providers.ProviderStatusError(mapped, message), secret)
}

func anrokErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail", "type"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func anrokRequiredString(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(value), nil
}

// anrokListBody reads the shared cursor/limit body fields. An explicit cursor
// must be a non-empty string and limit must fit the action's maximum.
func anrokListBody(input map[string]any, maxLimit int) (map[string]any, error) {
	body := map[string]any{}
	if raw, exists := input["cursor"]; exists && raw != nil {
		cursor, ok := raw.(string)
		if !ok || strings.TrimSpace(cursor) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "cursor must be a non-empty string.")
		}
		body["cursor"] = cursor
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 || value > maxLimit {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and %d.", maxLimit)
		}
		body["limit"] = value
	}

	return body, nil
}

func anrokSetFilter(body, input map[string]any) error {
	raw, exists := input["filter"]
	if !exists || raw == nil {
		return nil
	}
	filter, ok := raw.(map[string]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "filter must be an object.")
	}
	body["filter"] = filter

	return nil
}

func anrokRejectCursorAndFilter(input map[string]any) error {
	_, hasCursor := input["cursor"]
	_, hasFilter := input["filter"]
	if hasCursor && hasFilter {
		return contract.Errorf(contract.ErrInvalidInput, "cursor and filter cannot both be provided.")
	}

	return nil
}

func anrokObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is invalid.", label)
	}

	return record, nil
}

// anrokProxy forwards caller requests to the Anrok API with the Connection's
// Bearer credential.
type anrokProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAnrokProxy() *anrokProxy {
	return &anrokProxy{
		baseURL: anrokBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{
					"accept":       "application/json",
					"content-type": "application/json",
				}
			},
		},
	}
}

func (p *anrokProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Anrok")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Anrok Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
