package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const coresignalAPIBaseURL = "https://api.coresignal.com/cdapi/v2"

type coresignalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoresignalExecutor() *coresignalExecutor {
	return &coresignalExecutor{client: http.DefaultClient, baseURL: coresignalAPIBaseURL}
}

func (e *coresignalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "coresignal.search_base_companies", "coresignal.preview_base_companies", "coresignal.collect_base_company":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Coresignal", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodPost
	path := "/company_base/search/filter"
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "coresignal.search_base_companies":
		body = req.Input
	case "coresignal.preview_base_companies":
		path = "/company_base/search/filter/preview"
		body = map[string]any{}
		for key, value := range req.Input {
			if key != "page" {
				body[key] = value
			}
		}
		if page, exists := req.Input["page"]; exists && page != nil {
			query.Set("page", providers.ProviderStringValue(page))
		}
	case "coresignal.collect_base_company":
		method = http.MethodGet
		identifier, err := providers.ProviderInputString(req.Input, "companyIdentifier")
		if err != nil {
			return nil, err
		}
		path = "/company_base/collect/" + providers.JSEncode(identifier)
		if fields, ok := req.Input["fields"].([]any); ok {
			for _, field := range fields {
				query.Add("fields", providers.ProviderStringValue(field))
			}
		}
	}
	if body == nil {
		body = map[string]any{}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"content-type":  "application/json",
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := coresignalDecode(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	switch req.ActionID {
	case "coresignal.collect_base_company":
		company, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Coresignal collect returned an invalid payload.")
		}
		return map[string]any{"company": company}, nil
	default:
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Coresignal response must be an array.")
		}
		if req.ActionID == "coresignal.search_base_companies" {
			ids := make([]any, 0, len(items))
			for _, item := range items {
				record, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Coresignal search returned an invalid company ID.")
				}
				id, ok, _ := providers.ProviderOptionalInt(record, "id")
				if !ok || id <= 0 {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Coresignal search returned an invalid company ID.")
				}
				ids = append(ids, id)
			}
			return map[string]any{"ids": ids}, nil
		}
		return map[string]any{"records": items}, nil
	}
}

func coresignalDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "Coresignal returned malformed JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if text, ok := errors[0].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
