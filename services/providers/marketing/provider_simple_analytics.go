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

const (
	simpleAnalyticsBaseURL   = "https://simpleanalytics.com"
	simpleAnalyticsEventsURL = "https://queue.simpleanalyticscdn.com/events"
)

var simpleAnalyticsStatsFields = []string{
	"pageviews", "visitors", "pages", "countries", "referrers", "browser_names",
	"os_names", "device_types", "seconds_on_page",
}

type simpleAnalyticsExecutor struct {
	client    *http.Client
	baseURL   string
	eventsURL string
}

func NewSimpleAnalyticsExecutor() *simpleAnalyticsExecutor {
	return &simpleAnalyticsExecutor{
		client:    http.DefaultClient,
		baseURL:   simpleAnalyticsBaseURL,
		eventsURL: simpleAnalyticsEventsURL,
	}
}

type simpleAnalyticsCredential struct {
	apiKey string
	userID string
}

func simpleAnalyticsResolveCredential(credentials string) (simpleAnalyticsCredential, string, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Simple Analytics")
	if err != nil {
		return simpleAnalyticsCredential{}, "", err
	}
	var extra struct {
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return simpleAnalyticsCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Simple Analytics Connection credential must be JSON with an apiKey and userId.")
	}
	userID := strings.TrimSpace(extra.UserID)
	if userID == "" {
		return simpleAnalyticsCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Simple Analytics Connection credential needs a userId.")
	}
	return simpleAnalyticsCredential{apiKey: apiKey, userID: userID}, apiKey, nil
}

func (e *simpleAnalyticsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, secret, err := simpleAnalyticsResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var call providers.ProviderCall
	var transform func([]byte, int) (any, error)

	switch req.ActionID {
	case "simple_analytics.list_websites":
		call = providers.ProviderCall{Method: http.MethodGet, URL: strings.TrimRight(e.baseURL, "/") + "/api/websites"}
		call.Headers = simpleAnalyticsHeaders(credential)
		transform = simpleAnalyticsWebsites
	case "simple_analytics.get_aggregated_stats":
		hostname, err := providers.ProviderInputString(input, "hostname")
		if err != nil {
			return nil, err
		}
		fields := append([]string{}, simpleAnalyticsStatsFields...)
		if include, _, err := providers.OptionalBool(input, "includeHistogram"); err != nil {
			return nil, err
		} else if include {
			fields = append(fields, "histogram")
		}
		query := url.Values{"fields": {strings.Join(fields, ",")}, "info": {"false"}, "version": {"6"}}
		for _, key := range []string{"start", "end", "timezone", "page", "referrer"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		if names, ok, err := providers.ProviderStringList(input, "eventNames"); err != nil {
			return nil, err
		} else if ok && len(names) > 0 {
			query.Set("events", strings.Join(names, ","))
		}
		call = providers.ProviderCall{Method: http.MethodGet, URL: strings.TrimRight(e.baseURL, "/") + "/" + providers.JSEncode(hostname) + ".json?" + query.Encode()}
		call.Headers = simpleAnalyticsHeaders(credential)
		call.Headers["Api-Key"] = credential.apiKey
		delete(call.Headers, "User-Id")
		transform = func(raw []byte, status int) (any, error) {
			object, err := providers.ProviderJSONObject(raw, "Simple Analytics")
			if err != nil {
				return nil, err
			}
			rawCopy := make(map[string]any, len(object))
			for key, value := range object {
				rawCopy[key] = value
			}
			object["raw"] = rawCopy
			return object, nil
		}
	case "simple_analytics.export_data_points":
		hostname, err := providers.ProviderInputString(input, "hostname")
		if err != nil {
			return nil, err
		}
		start, err := providers.ProviderInputString(input, "start")
		if err != nil {
			return nil, err
		}
		end, err := providers.ProviderInputString(input, "end")
		if err != nil {
			return nil, err
		}
		format := providers.ProviderOptionalString(input, "format")
		if format == "" {
			format = "csv"
		}
		query := url.Values{"version": {"6"}, "format": {format}, "hostname": {hostname}, "start": {start}, "end": {end}}
		for _, key := range []string{"timezone", "type"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		if fields, ok, err := providers.ProviderStringList(input, "fields"); err != nil {
			return nil, err
		} else if ok && len(fields) > 0 {
			query.Set("fields", strings.Join(fields, ","))
		}
		call = providers.ProviderCall{Method: http.MethodGet, URL: strings.TrimRight(e.baseURL, "/") + "/api/export/datapoints?" + query.Encode()}
		call.Headers = simpleAnalyticsHeaders(credential)
		formatCopy := format
		transform = func(raw []byte, _ int) (any, error) {
			if formatCopy == "csv" {
				return map[string]any{"format": "csv", "csv": string(raw)}, nil
			}
			value, err := providers.ProviderJSONValue(raw)
			if err != nil {
				return nil, err
			}
			return map[string]any{"format": "json", "raw": value}, nil
		}
	case "simple_analytics.send_event":
		eventType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		hostname, err := providers.ProviderInputString(input, "hostname")
		if err != nil {
			return nil, err
		}
		ua, err := providers.ProviderInputString(input, "ua")
		if err != nil {
			return nil, err
		}
		event := "pageview"
		if eventType != "pageview" {
			event, err = providers.ProviderInputString(input, "event")
			if err != nil {
				return nil, err
			}
		}
		body := map[string]any{"type": eventType, "hostname": hostname, "event": event, "ua": ua}
		for _, key := range []string{"path", "referrer", "source", "campaign"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				body[key] = value
			}
		}
		if metadata, ok, err := providers.ProviderObject(input, "metadata"); err != nil {
			return nil, err
		} else if ok {
			clean := map[string]any{}
			for key, value := range metadata {
				switch value.(type) {
				case string, float64, int, bool:
					clean[key] = value
				}
			}
			if len(clean) > 0 {
				body["metadata"] = clean
			}
		}
		call = providers.ProviderCall{Method: http.MethodPost, URL: e.eventsURL, Body: body}
		call.Headers = map[string]string{"content-type": "application/json", "user-agent": ua, "accept": "application/json"}
		transform = simpleAnalyticsEvent
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Simple Analytics")
	}
	out, err := transform(raw, status)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func simpleAnalyticsHeaders(credential simpleAnalyticsCredential) map[string]string {
	return map[string]string{
		"accept":       "application/json",
		"Api-Key":      credential.apiKey,
		"User-Id":      credential.userID,
		"content-type": "application/json",
		"user-agent":   providers.ProviderUserAgent,
	}
}

func simpleAnalyticsWebsites(raw []byte, _ int) (any, error) {
	object, err := providers.ProviderJSONObject(raw, "Simple Analytics")
	if err != nil {
		return nil, err
	}
	websites := []any{}
	if items, ok := object["websites"].([]any); ok {
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			summary := map[string]any{
				"hostname":     providers.ProviderStringOrEmpty(entry["hostname"]),
				"is_public":    false,
				"timezone":     "",
				"has_ssl":      false,
				"has_script":   false,
				"pageviews":    float64(0),
				"events":       float64(0),
				"own_hostname": nil,
			}
			for _, key := range []string{"is_public", "has_ssl", "has_script"} {
				if value, ok := entry[key].(bool); ok {
					summary[key] = value
				}
			}
			for _, key := range []string{"timezone", "own_hostname"} {
				if value, ok := entry[key].(string); ok {
					summary[key] = value
				}
			}
			for _, key := range []string{"pageviews", "events"} {
				if value, ok := entry[key].(float64); ok {
					summary[key] = value
				}
			}
			websites = append(websites, summary)
		}
	}
	success := true
	if value, ok := object["success"].(bool); ok {
		success = value
	}
	return map[string]any{"success": success, "websites": websites}, nil
}

func simpleAnalyticsEvent(raw []byte, _ int) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{"success": true}, nil
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(text), &object); err != nil {
		return map[string]any{"success": true, "message": text}, nil
	}
	success := true
	if value, ok := object["success"].(bool); ok {
		success = value
	}
	result := map[string]any{"success": success}
	if message, ok := object["message"].(string); ok {
		result["message"] = message
	}
	return result, nil
}
