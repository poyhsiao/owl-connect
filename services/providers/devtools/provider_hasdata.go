package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hasdataBaseURL = "https://api.hasdata.com"

// hasdataExecutor implements the HasData web scrape and Google SERP actions.
type hasdataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHasdataExecutor() *hasdataExecutor {
	return &hasdataExecutor{client: http.DefaultClient, baseURL: hasdataBaseURL}
}

func (e *hasdataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "hasdata.scrape_web":
		body, err := hasdataWebScrapeBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, req, providers.ProviderCall{Method: http.MethodPost, URL: e.baseURL + "/scrape/web", Body: body})
		if err != nil {
			return nil, err
		}

		return map[string]any{"payload": payload}, nil
	case "hasdata.search_google_serp":
		path, err := hasdataGoogleSerpPath(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, req, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path})
		if err != nil {
			return nil, err
		}

		return map[string]any{"payload": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *hasdataExecutor) request(ctx context.Context, req contract.ExecuteRequest, call providers.ProviderCall) (map[string]any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "HasData", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, err := hasdataPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(hasdataErrorMessage(payload), auth.HeaderValue))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HasData response must be a JSON object.")
	}

	return record, nil
}

func hasdataPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HasData response returned an empty body.")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HasData response returned invalid JSON.")
	}

	return payload, nil
}

func hasdataWebScrapeBody(input map[string]any) (map[string]any, error) {
	rawURL, ok := input["url"].(string)
	if !ok || rawURL == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	body := map[string]any{"url": rawURL}

	outputFormat := []string{"json"}
	if items, err := hasdataOptionalStringArray(input, "outputFormat"); err != nil {
		return nil, err
	} else if items != nil {
		outputFormat = items
		hasJSON := false
		for _, item := range items {
			if item == "json" {
				hasJSON = true
			}
		}
		if !hasJSON {
			outputFormat = append([]string{"json"}, items...)
		}
	}
	body["outputFormat"] = outputFormat

	for _, name := range []string{"proxyType", "proxyCountry", "waitFor"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			body[name] = value
		}
	}
	for _, name := range []string{"screenshot", "extractEmails", "extractLinks", "blockResources", "blockAds", "jsRendering"} {
		if value, ok := input[name].(bool); ok {
			body[name] = value
		}
	}
	if wait, ok := input["wait"].(float64); ok {
		body["wait"] = wait
	}
	for _, name := range []string{"extractRules", "headers"} {
		if value, ok := input[name]; ok && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", name)
			}
			strings := make(map[string]any, len(record))
			for key, child := range record {
				strings[key] = fmt.Sprint(child)
			}
			body[name] = strings
		}
	}
	if value, ok := input["aiExtractRules"]; ok && value != nil {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "aiExtractRules must be an object.")
		}
		body["aiExtractRules"] = record
	}
	if items, err := hasdataOptionalStringArray(input, "blockUrls"); err != nil {
		return nil, err
	} else if items != nil {
		body["blockUrls"] = items
	}
	if value, ok := input["jsScenario"]; ok && value != nil {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "jsScenario must be an array.")
		}
		body["jsScenario"] = items
	}

	return body, nil
}

func hasdataGoogleSerpPath(input map[string]any) (string, error) {
	q, ok := input["q"].(string)
	if !ok || q == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "q is required.")
	}
	tbm := providers.ProviderOptionalString(input, "tbm")
	if number, ok := input["start"].(float64); ok {
		if tbm == "lcl" && math.Mod(number, 20) != 0 {
			return "", contract.Errorf(contract.ErrInvalidInput, "start must be a multiple of 20 when tbm is lcl.")
		}
	}

	query := url.Values{}
	query.Set("q", q)
	for _, name := range []string{
		"location", "uule", "domain", "gl", "hl", "lr", "tbs", "safe", "deviceType", "ludocid", "lsig", "kgmid", "si",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range []string{"filter", "nfpr", "start", "num"} {
		if number, ok := input[name].(float64); ok {
			query.Set(name, formatProviderNumber(number))
		}
	}
	if tbm != "" {
		query.Set("tbm", tbm)
	}

	return "/scrape/google/serp?" + query.Encode(), nil
}

func hasdataOptionalStringArray(input map[string]any, name string) ([]string, error) {
	value, ok := input[name]
	if !ok {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain strings.", name)
		}
		result = append(result, text)
	}

	return result, nil
}

func hasdataErrorMessage(payload any) string {
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"message", "error", "detail"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	serialized, err := json.Marshal(payload)
	if err != nil || len(serialized) == 0 {
		return ""
	}
	const maxLength = 300
	if len(serialized) <= maxLength {
		return string(serialized)
	}

	return string(serialized[:maxLength]) + "..."
}

func formatProviderNumber(value float64) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%d", int64(value))
	}

	return fmt.Sprintf("%v", value)
}
