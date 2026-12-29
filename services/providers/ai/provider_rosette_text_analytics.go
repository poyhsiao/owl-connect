package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	rosetteAPIBaseURL   = "https://analytics.babelstreet.com/rest/v1"
	rosetteAPIKeyHeader = "X-BabelStreetAPI-Key"
)

type rosetteTextAnalyticsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRosetteTextAnalyticsExecutor() *rosetteTextAnalyticsExecutor {
	return &rosetteTextAnalyticsExecutor{client: http.DefaultClient, baseURL: rosetteAPIBaseURL}
}

var rosetteEndpoints = map[string]string{
	"rosette_text_analytics.identify_language":   "/language",
	"rosette_text_analytics.extract_entities":    "/entities",
	"rosette_text_analytics.analyze_sentiment":   "/sentiment",
	"rosette_text_analytics.identify_categories": "/categories",
	"rosette_text_analytics.identify_tokens":     "/tokens",
}

func (e *rosetteTextAnalyticsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	endpoint, ok := rosetteEndpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Rosette Text Analytics", providers.APIKeyHeader(rosetteAPIKeyHeader, ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if content, _ := input["content"].(string); strings.TrimSpace(content) == "" {
		if uri, _ := input["contentUri"].(string); strings.TrimSpace(uri) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "content or contentUri is required.")
		}
	}
	body := map[string]any{}
	for _, key := range []string{"content", "contentUri", "language", "options"} {
		if value, exists := input[key]; exists && value != nil {
			body[key] = value
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Rosette Text Analytics")
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Rosette Text Analytics"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Rosette Text Analytics"), secret)
	}
	out := map[string]any{"raw": payload}
	switch req.ActionID {
	case "rosette_text_analytics.identify_language":
		detections, ok := payload["languageDetections"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rosette response omitted languageDetections.")
		}
		out["languageDetections"] = detections
	case "rosette_text_analytics.extract_entities":
		entities := payload["entitiesResponse"]
		if entities == nil {
			entities = payload["entities"]
		}
		out["entitiesResponse"] = entities
	case "rosette_text_analytics.analyze_sentiment":
		out["document"] = payload["document"]
		out["entities"] = payload["entities"]
	case "rosette_text_analytics.identify_categories":
		out["categories"] = payload["categories"]
	default:
		tokens, ok := payload["tokens"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rosette response omitted tokens.")
		}
		values := make([]string, 0, len(tokens))
		for _, token := range tokens {
			values = append(values, providers.ProviderStringValue(token))
		}
		out["tokens"] = values
	}
	return out, nil
}
