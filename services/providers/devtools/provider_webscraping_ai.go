package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const webscrapingAiDefaultBaseURL = "https://api.webscraping.ai"

type webscrapingAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWebscrapingAiExecutor() *webscrapingAiExecutor {
	return &webscrapingAiExecutor{client: http.DefaultClient, baseURL: webscrapingAiDefaultBaseURL}
}

func (e *webscrapingAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "WebScraping.AI", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	accept := "application/json"
	var path string
	switch req.ActionID {
	case "webscraping_ai.get_account_info":
		path = "/account"
	case "webscraping_ai.fetch_html", "webscraping_ai.extract_text", "webscraping_ai.select_html", "webscraping_ai.select_multiple_html":
		if err := webscrapingAiCommonQuery(query, input); err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		switch req.ActionID {
		case "webscraping_ai.fetch_html":
			path, accept = "/html", "text/html, text/plain, application/json"
			query.Set("format", "text")
			if value, ok, err := providers.OptionalBool(input, "returnScriptResult"); err == nil && ok {
				query.Set("return_script_result", strconv.FormatBool(value))
			}
		case "webscraping_ai.extract_text":
			path, accept = "/text", "text/plain, text/html, text/xml, application/json"
			if value := providers.ProviderOptionalString(input, "textFormat"); value != "" {
				query.Set("text_format", value)
			}
			if value, ok, err := providers.OptionalBool(input, "returnLinks"); err == nil && ok {
				query.Set("return_links", strconv.FormatBool(value))
			}
		case "webscraping_ai.select_html":
			path, accept = "/selected", "text/html, text/plain, application/json"
			selector := providers.ProviderOptionalString(input, "selector")
			if selector == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "selector is required.")
			}
			query.Set("selector", selector)
			query.Set("format", "text")
		default:
			path, accept = "/selected-multiple", "application/json"
			selectors, ok, err := providers.OptionalStringSlice(input, "selectors")
			if err != nil {
				return nil, err
			}
			if !ok || len(selectors) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "selectors is required.")
			}
			for _, selector := range selectors {
				query.Add("selectors", selector)
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var responseHeader http.Header
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            target,
		Headers:        map[string]string{"accept": accept},
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := webscrapingAiErrorMessage(raw)
		if message == "" {
			message = "WebScraping.AI request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	contentType := responseHeader.Get("Content-Type")
	if req.ActionID == "webscraping_ai.get_account_info" {
		value, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WebScraping.AI account response was not valid JSON.")
		}
		account, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WebScraping.AI account response must be an object.")
		}
		return map[string]any{"account": account}, nil
	}
	if req.ActionID == "webscraping_ai.select_multiple_html" {
		value, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WebScraping.AI selected areas response must be an array.")
		}
		areas, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WebScraping.AI selected areas response must be an array.")
		}
		result := []any{}
		for _, item := range areas {
			text, ok := item.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "WebScraping.AI selected areas response must contain strings.")
			}
			result = append(result, text)
		}
		return map[string]any{"areas": result, "statusCode": status, "contentType": contentType}, nil
	}
	return map[string]any{"content": string(raw), "statusCode": status, "contentType": contentType}, nil
}

func webscrapingAiCommonQuery(query url.Values, input map[string]any) error {
	targetURL := providers.ProviderOptionalString(input, "url")
	if targetURL == "" {
		return contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	parsed, err := url.Parse(targetURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return contract.Errorf(contract.ErrInvalidInput, "url must be a public http(s) URL without credentials.")
	}
	query.Set("url", targetURL)
	if headers, ok := input["headers"]; ok && headers != nil {
		record, ok := headers.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "headers must be an object.")
		}
		flat := map[string]string{}
		for key, value := range record {
			text, ok := value.(string)
			if !ok {
				return contract.Errorf(contract.ErrInvalidInput, "headers values must be strings.")
			}
			flat[key] = text
		}
		encoded, _ := json.Marshal(flat)
		query.Set("headers", string(encoded))
	}
	if number, ok, err := providers.ProviderOptionalInt(input, "timeout"); err == nil && ok {
		query.Set("timeout", strconv.Itoa(number))
	}
	if value, ok, err := providers.OptionalBool(input, "js"); err == nil && ok {
		query.Set("js", strconv.FormatBool(value))
	}
	if number, ok, err := providers.ProviderOptionalInt(input, "jsTimeout"); err == nil && ok {
		query.Set("js_timeout", strconv.Itoa(number))
	}
	for inputKey, queryKey := range map[string]string{
		"waitFor": "wait_for", "proxy": "proxy", "country": "country", "device": "device", "jsScript": "js_script",
	} {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
	for inputKey, queryKey := range map[string]string{
		"errorOn404": "error_on_404", "errorOnRedirect": "error_on_redirect",
	} {
		if value, ok, err := providers.OptionalBool(input, inputKey); err == nil && ok {
			query.Set(queryKey, strconv.FormatBool(value))
		}
	}
	return nil
}

func webscrapingAiErrorMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return text
	}
	record, _ := value.(map[string]any)
	if record == nil {
		return text
	}
	message, _ := record["message"].(string)
	statusMessage, _ := record["status_message"].(string)
	if message != "" && statusMessage != "" {
		return message + ": " + statusMessage
	}
	if message != "" {
		return message
	}
	return statusMessage
}
