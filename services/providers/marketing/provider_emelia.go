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

const emeliaAPIBaseURL = "https://api.emelia.io"

type emeliaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEmeliaExecutor() *emeliaExecutor {
	return &emeliaExecutor{client: http.DefaultClient, baseURL: emeliaAPIBaseURL}
}

func (e *emeliaExecutor) request(ctx context.Context, apiKey, path string, query url.Values) (any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint,
		Headers: map[string]string{"authorization": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Emelia returned malformed JSON.")
	}

	return payload, nil
}

func emeliaQuery(input map[string]any, fields ...string) url.Values {
	query := url.Values{}
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil && value != "" {
			query.Set(field, providers.ProviderStringValue(value))
		}
	}

	return query
}

func emeliaExtractArray(payload any, keys ...string) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range keys {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}

	return []any{}
}

func (e *emeliaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Emelia", providers.APIKeyHeader("authorization", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	input := req.Input

	var path string
	var query url.Values
	switch req.ActionID {
	case "emelia.list_campaigns":
		path = "/emails/campaigns"
		query = emeliaQuery(input, "page", "limit", "search")
	case "emelia.get_campaign":
		id, err := providers.ProviderInputString(input, "campaignId")
		if err != nil {
			return nil, err
		}
		path = "/emails/campaigns/" + providers.JSEncode(id)
	case "emelia.list_campaign_contacts":
		path = "/emails/campaign/contacts"
		query = emeliaQuery(input, "campaignId", "page")
	case "emelia.get_campaign_activities":
		id, err := providers.ProviderInputString(input, "campaignId")
		if err != nil {
			return nil, err
		}
		path = "/emails/campaigns/" + providers.JSEncode(id) + "/activities"
		query = emeliaQuery(input, "page", "type", "query", "contactId", "versionId")
	case "emelia.list_email_providers":
		path = "/email-providers"
	case "emelia.list_webhooks":
		path = "/webhook"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Emelia action %q.", req.ActionID)
	}

	payload, err := e.request(ctx, apiKey, path, query)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "emelia.list_campaigns":
		return map[string]any{"campaigns": emeliaExtractArray(payload, "campaigns")}, nil
	case "emelia.get_campaign":
		record, _ := payload.(map[string]any)
		if nested, ok := record["campaign"].(map[string]any); ok {
			return map[string]any{"campaign": nested}, nil
		}

		return map[string]any{"campaign": record}, nil
	case "emelia.list_campaign_contacts":
		result := map[string]any{"contacts": emeliaExtractArray(payload, "contacts", "list")}
		if record, ok := payload.(map[string]any); ok {
			if count, ok := record["count"]; ok {
				result["count"] = count
			}
		}

		return result, nil
	case "emelia.get_campaign_activities":
		return map[string]any{"activities": emeliaExtractArray(payload, "activities")}, nil
	case "emelia.list_email_providers":
		return map[string]any{"providers": emeliaExtractArray(payload, "providers")}, nil
	case "emelia.list_webhooks":
		return map[string]any{"webhooks": emeliaExtractArray(payload, "webhooks")}, nil
	}

	return payload, nil
}

type emeliaProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEmeliaProxy() *emeliaProxy {
	return &emeliaProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: emeliaAPIBaseURL,
	}
}

func (p *emeliaProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Emelia", providers.APIKeyHeader("authorization", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string { return map[string]string{"authorization": apiKey} }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
