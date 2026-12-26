package marketing

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lemlistAPIBaseURL = "https://api.lemlist.com/api"

type lemlistExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLemlistExecutor() *lemlistExecutor {
	return &lemlistExecutor{client: http.DefaultClient, baseURL: lemlistAPIBaseURL}
}

func (e *lemlistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lemlist.get_team", "lemlist.list_campaigns", "lemlist.get_campaign", "lemlist.list_campaign_leads":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "lemlist")
	if err != nil {
		return nil, err
	}
	auth := providers.APIKeyAuth{HeaderName: "authorization", HeaderValue: "Basic " + lemlistBasic(secret)}

	switch req.ActionID {
	case "lemlist.get_team":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/team", nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "lemlist team response must be an object.")
		}
		return map[string]any{"team": lemlistNormalizeObject(record)}, nil
	case "lemlist.list_campaigns":
		query := url.Values{"version": {"v2"}}
		for _, field := range []string{"limit", "offset", "page", "sortBy", "sortOrder", "status", "createdBy"} {
			lemlistQueryField(query, req.Input, field)
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/campaigns", query)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, lemlistListError("campaigns")
		}
		return map[string]any{"campaigns": lemlistNormalizeList(items)}, nil
	case "lemlist.get_campaign":
		id, err := providers.ProviderInputString(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/campaigns/"+providers.JSEncode(id), nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "lemlist campaign response must be an object.")
		}
		return map[string]any{"campaign": lemlistNormalizeObject(record)}, nil
	case "lemlist.list_campaign_leads":
		id, err := providers.ProviderInputString(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		lemlistQueryField(query, req.Input, "state")
		lemlistQueryField(query, req.Input, "limit")
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/campaigns/"+providers.JSEncode(id)+"/leads/", query)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, lemlistListError("leads")
		}
		return map[string]any{"leads": lemlistNormalizeList(items)}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *lemlistExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "lemlist response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lemlistErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return payload, nil
}

func lemlistErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "errorMessage", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}

func lemlistListError(label string) error {
	return contract.Errorf(contract.ErrProviderRequest, "lemlist %s response must be an array.", label)
}

func lemlistQueryField(query url.Values, input map[string]any, field string) {
	if value, ok := input[field]; ok && value != nil {
		text := providers.ProviderStringValue(value)
		if text != "" {
			query.Set(field, text)
		}
	}
}

func lemlistNormalizeObject(record map[string]any) map[string]any {
	return record
}

func lemlistNormalizeList(items []any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, lemlistNormalizeObject(record))
		}
	}
	return out
}

func lemlistBasic(secret string) string {
	return base64.StdEncoding.EncodeToString([]byte(":" + secret))
}
