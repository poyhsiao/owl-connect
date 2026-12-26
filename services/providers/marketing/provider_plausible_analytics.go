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

const plausibleAnalyticsDefaultBaseURL = "https://plausible.io"

type plausibleAnalyticsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlausibleAnalyticsExecutor() *plausibleAnalyticsExecutor {
	return &plausibleAnalyticsExecutor{client: http.DefaultClient, baseURL: plausibleAnalyticsDefaultBaseURL}
}

type plausibleAnalyticsCredential struct {
	apiKey  string
	siteID  string
	baseURL string
}

func plausibleAnalyticsResolveCredential(credentials string) (plausibleAnalyticsCredential, string, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Plausible Analytics")
	if err != nil {
		return plausibleAnalyticsCredential{}, "", err
	}
	var extra struct {
		SiteID  string `json:"siteId"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return plausibleAnalyticsCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Plausible Analytics Connection credential must be JSON with an apiKey and siteId.")
	}
	siteID := strings.TrimSpace(extra.SiteID)
	if siteID == "" {
		return plausibleAnalyticsCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Plausible Analytics Connection credential needs a siteId.")
	}
	baseURL := plausibleAnalyticsDefaultBaseURL
	if trimmed := strings.TrimSpace(extra.BaseURL); trimmed != "" {
		parsed, err := url.Parse(trimmed)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return plausibleAnalyticsCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Plausible Analytics Connection baseUrl must be an HTTPS URL.")
		}
		baseURL = strings.TrimRight(trimmed, "/")
	}
	return plausibleAnalyticsCredential{apiKey: apiKey, siteID: siteID, baseURL: baseURL}, apiKey, nil
}

func (e *plausibleAnalyticsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, secret, err := plausibleAnalyticsResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL

	switch req.ActionID {
	case "plausible_analytics.query_stats", "plausible_analytics.get_timeseries_stats", "plausible_analytics.get_breakdown_stats":
		payload := map[string]any{
			"site_id":    plausibleAnalyticsSiteID(req.Input, credential.siteID, "site_id"),
			"date_range": req.Input["date_range"],
			"metrics":    req.Input["metrics"],
		}
		if err := plausibleAnalyticsRequired(req.Input, "date_range", "metrics"); err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "plausible_analytics.get_timeseries_stats":
			interval, err := providers.ProviderInputString(req.Input, "interval")
			if err != nil {
				return nil, err
			}
			payload["dimensions"] = []string{interval}
		case "plausible_analytics.get_breakdown_stats":
			dimension, err := providers.ProviderInputString(req.Input, "dimension")
			if err != nil {
				return nil, err
			}
			payload["dimensions"] = []string{dimension}
		default:
			if dimensions, ok, err := providers.ProviderStringList(req.Input, "dimensions"); err != nil {
				return nil, err
			} else if ok {
				payload["dimensions"] = dimensions
			}
		}
		for _, key := range []string{"filters", "order_by"} {
			if value, ok := req.Input[key].([]any); ok {
				payload[key] = value
			}
		}
		for _, key := range []string{"include", "pagination"} {
			if value, ok, err := providers.ProviderOptionalObject(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				payload[key] = value
			}
		}
		call := providers.ProviderCall{
			Method:  http.MethodPost,
			URL:     strings.TrimRight(baseURL, "/") + "/api/v2/query",
			Headers: map[string]string{"Authorization": "Bearer " + credential.apiKey, "Content-Type": "application/json", "accept": "application/json"},
			Body:    payload,
		}
		raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Plausible Analytics", secret, true)
		if err != nil {
			return nil, err
		}
		object, err := providers.ProviderJSONObject(raw, "Plausible Analytics stats")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if _, ok := object["results"].([]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "plausible stats response is missing results")
		}
		return object, nil

	case "plausible_analytics.record_event":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		eventURL, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{
			"domain": plausibleAnalyticsSiteID(req.Input, credential.siteID, "domain"),
			"name":   name,
			"url":    eventURL,
		}
		for _, key := range []string{"referrer", "revenue", "props", "interactive"} {
			if value := req.Input[key]; value != nil {
				payload[key] = value
			}
		}
		headers := map[string]string{"Content-Type": "application/json", "accept": "application/json", "User-Agent": providers.ProviderUserAgent}
		if agent := providers.ProviderOptionalString(req.Input, "userAgent"); agent != "" {
			headers["User-Agent"] = agent
		}
		if forwarded := providers.ProviderOptionalString(req.Input, "forwardedFor"); forwarded != "" {
			headers["X-Forwarded-For"] = forwarded
		}
		if debug, ok, err := providers.OptionalBool(req.Input, "debugRequest"); err != nil {
			return nil, err
		} else if ok && debug {
			headers["X-Debug-Request"] = "true"
		}
		call := providers.ProviderCall{
			Method: http.MethodPost, URL: strings.TrimRight(baseURL, "/") + "/api/event", Headers: headers, Body: payload,
		}
		raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Plausible Analytics", secret, false)
		if err != nil {
			return nil, err
		}
		return providers.ProviderJSONValue(raw)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func plausibleAnalyticsSiteID(input map[string]any, fallback, key string) string {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		return value
	}
	return fallback
}

func plausibleAnalyticsRequired(input map[string]any, keys ...string) error {
	for _, key := range keys {
		value := input[key]
		if value == nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) == "" {
				return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		case []any:
			if len(typed) == 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", key)
			}
		}
	}
	return nil
}
