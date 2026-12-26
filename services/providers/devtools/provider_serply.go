package devtools

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const serplyBaseURL = "https://api.serply.io"

type serplyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSerplyExecutor() *serplyExecutor {
	return &serplyExecutor{client: http.DefaultClient, baseURL: serplyBaseURL}
}

var serplyPaths = map[string]string{
	"serply.google_search":         "/v1/search",
	"serply.google_news_search":    "/v1/news",
	"serply.google_video_search":   "/v1/video",
	"serply.google_scholar_search": "/v1/scholar",
}

func (e *serplyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := serplyPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Serply", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"x-api-key": auth.HeaderValue, "accept": "application/json"}
	for key, header := range map[string]string{"proxyLocation": "x-proxy-location", "userAgent": "x-user-agent"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			headers[header] = value
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path + "/" + providers.JSEncode(query)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(serplyStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Serply returned an invalid JSON payload."), secret)
	}
	if req.ActionID == "serply.google_news_search" {
		out := map[string]any{"feed": record["feed"]}
		if _, ok := out["feed"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Serply returned an invalid news feed payload.")
		}
		if entities, ok := record["entities"].([]any); ok {
			out["entities"] = entities
		}
		return out, nil
	}
	results, ok := record["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Serply returned an invalid results payload.")
	}
	for _, item := range results {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Serply returned an invalid results payload.")
		}
	}
	total, ok := record["total"].(float64)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Serply returned an invalid total payload.")
	}
	out := map[string]any{"results": results, "total": total}
	for _, key := range []string{"answer", "answers"} {
		if value, present := record[key]; present {
			out["answer"] = value
			break
		}
	}
	for _, key := range []string{"ts", "device_region", "device_type"} {
		if value, present := record[key]; present && value != nil {
			out[key] = value
		}
	}
	return out, nil
}

func serplyStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if message == "" {
		message = "Serply request failed"
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case http.StatusTooManyRequests, http.StatusForbidden:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
