package services

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const scrapflyBaseURL = "https://api.scrapfly.io"

// scrapflyExecutor implements the Scrapfly scrape and monitoring actions.
type scrapflyExecutor struct {
	client  *http.Client
	baseURL string
}

func newScrapflyExecutor() *scrapflyExecutor {
	return &scrapflyExecutor{client: http.DefaultClient, baseURL: scrapflyBaseURL}
}

func (e *scrapflyExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Scrapfly", apiKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	path := ""
	params := url.Values{}
	method := http.MethodGet
	rawBody := ""
	headers := map[string]string{}
	switch req.ActionID {
	case "scrapfly.scrape":
		target, err := providerInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		params.Set("url", target)
		for name, field := range map[string]string{
			"country":           "country",
			"proxy_pool":        "proxy_pool",
			"format":            "format",
			"wait_for_selector": "wait_for_selector",
			"session":           "session",
			"correlation_id":    "correlation_id",
		} {
			if value := providerOptionalString(req.Input, field); value != "" {
				params.Set(name, value)
			}
		}
		for name, field := range map[string]string{
			"render_js":            "render_js",
			"asp":                  "asp",
			"retry":                "retry",
			"cache":                "cache",
			"cache_clear":          "cache_clear",
			"session_sticky_proxy": "session_sticky_proxy",
			"debug":                "debug",
		} {
			if value, ok := req.Input[field].(bool); ok {
				params.Set(name, strconv.FormatBool(value))
			}
		}
		for name, field := range map[string]string{"timeout": "timeout", "cache_ttl": "cache_ttl"} {
			value, ok, err := providerOptionalInt(req.Input, field)
			if err != nil {
				return nil, err
			}
			if ok {
				if name == "timeout" && (value < 1000 || value > 150000) {
					return nil, runtimeErr(ErrInvalidInput, "timeout must be between 1000 and 150000 milliseconds.")
				}
				if name == "cache_ttl" && value < 1 {
					return nil, runtimeErr(ErrInvalidInput, "cache_ttl must be at least 1.")
				}
				params.Set(name, strconv.Itoa(value))
			}
		}
		if headerValues, ok := req.Input["headers"].(map[string]any); ok {
			for name, value := range headerValues {
				if text, ok := value.(string); ok && text != "" {
					params.Set("headers["+name+"]", text)
				}
			}
		}
		if tags, ok := req.Input["tags"].([]any); ok {
			for _, tag := range tags {
				if text, ok := tag.(string); ok && text != "" {
					params.Add("tags[]", text)
				}
			}
		}
		if value := providerOptionalString(req.Input, "method"); value != "" {
			method = strings.ToUpper(value)
		}
		rawBody = providerOptionalString(req.Input, "body")
		contentType := providerOptionalString(req.Input, "content_type")
		if (method == http.MethodGet || method == http.MethodHead) && rawBody != "" {
			return nil, runtimeErr(ErrInvalidInput, "%s scrape requests cannot include body.", method)
		}
		if rawBody != "" && contentType == "" {
			return nil, runtimeErr(ErrInvalidInput, "content_type is required when body is set.")
		}
		if contentType != "" {
			headers["content-type"] = contentType
		}
		path = "/scrape"
	case "scrapfly.get_monitoring_metrics":
		path = "/scrape/monitoring/metrics"
		for name, field := range map[string]string{
			"aggregation": "aggregation",
			"period":      "period",
			"start":       "start",
			"end":         "end",
		} {
			if value := providerOptionalString(req.Input, field); value != "" {
				params.Set(name, value)
			}
		}
		if value, ok := req.Input["group_subdomain"].(bool); ok {
			params.Set("group_subdomain", strconv.FormatBool(value))
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	var responseHeaders http.Header
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:         method,
		URL:            e.baseURL + path + "?" + params.Encode(),
		RawBody:        rawBody,
		Headers:        headers,
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, scrapflyResponseError(payload, raw, status, responseHeaders)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Scrapfly returned an invalid response.")
	}

	metadata := scrapflyMetadata(status, responseHeaders)
	if req.ActionID == "scrapfly.get_monitoring_metrics" {
		return map[string]any{"metrics": object, "metadata": metadata, "headers": headerObject(responseHeaders)}, nil
	}
	result, ok := object["result"].(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Scrapfly returned an invalid scrape result.")
	}

	return map[string]any{
		"result":   result,
		"config":   nullableObject(object["config"]),
		"context":  nullableObject(object["context"]),
		"metadata": metadata,
		"headers":  headerObject(responseHeaders),
	}, nil
}

func scrapflyMetadata(status int, headers http.Header) map[string]any {
	return map[string]any{
		"status_code":          status,
		"api_cost":             headerInteger(headers, "x-scrapfly-api-cost"),
		"remaining_api_credit": headerInteger(headers, "x-scrapfly-remaining-api-credit"),
		"reject_code":          nullableString(headers.Get("x-scrapfly-reject-code")),
		"reject_description":   nullableString(headers.Get("x-scrapfly-reject-description")),
		"reject_retryable":     nullableString(headers.Get("x-scrapfly-reject-retryable")),
	}
}

func headerInteger(headers http.Header, name string) any {
	value := headers.Get(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}

	return parsed
}

func headerObject(headers http.Header) map[string]any {
	object := make(map[string]any, len(headers))
	for name, values := range headers {
		if len(values) > 0 {
			object[strings.ToLower(name)] = values[0]
		}
	}

	return object
}

func scrapflyResponseError(payload any, raw []byte, status int, headers http.Header) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message = stringOrEmpty(object["message"])
		if message == "" {
			message = stringOrEmpty(object["error"])
		}
		if message == "" {
			message = stringOrEmpty(object["detail"])
		}
	}
	if message == "" {
		message = headers.Get("x-scrapfly-reject-code")
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' {
		trimmed := strings.TrimSpace(string(raw))
		if len(trimmed) > 300 {
			trimmed = trimmed[:300] + "..."
		}
		message = trimmed
	}

	return providerStatusError(status, message)
}
