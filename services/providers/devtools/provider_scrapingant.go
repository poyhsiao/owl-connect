package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	scrapingantBaseURL        = "https://api.scrapingant.com/v2"
	scrapingantDefaultTimeout = 120 * time.Second
)

type scrapingantExecutor struct {
	client  *http.Client
	baseURL string
}

func NewScrapingantExecutor() *scrapingantExecutor {
	return &scrapingantExecutor{client: http.DefaultClient, baseURL: scrapingantBaseURL}
}

func (e *scrapingantExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ScrapingAnt", providers.APIKeyQuery("x-api-key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	query := url.Values{}
	query.Set("x-api-key", secret)
	headers := map[string]string{"accept": "application/json"}
	var body string
	var path string
	switch req.ActionID {
	case "scrapingant.get_api_credits_usage":
		path = "/usage"
	case "scrapingant.scrape_with_extended_json_output", "scrapingant.extract_content_as_markdown", "scrapingant.extract_data_with_ai":
		if err := scrapingantValidateInput(input); err != nil {
			return nil, err
		}
		method = providers.ProviderOptionalString(input, "method")
		if method == "" {
			method = http.MethodGet
		}
		if _, err := providers.ProviderInputString(input, "url"); err != nil {
			return nil, err
		}
		scrapingantBuildQuery(query, input, secret)
		customHeaders, _, err := providers.ProviderObject(input, "customHeaders")
		if err != nil {
			return nil, err
		}
		for key, value := range customHeaders {
			text := providers.ProviderStringOrEmpty(value)
			name := strings.TrimSpace(key)
			if name != "" && text != "" {
				headers["ant-"+name] = text
			}
		}
		if input["bodyJson"] != nil {
			raw, err := json.Marshal(input["bodyJson"])
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "bodyJson is not JSON serializable.")
			}
			body = string(raw)
			if _, ok := headers["ant-Content-Type"]; !ok {
				found := false
				for name := range headers {
					if strings.EqualFold(name, "ant-content-type") {
						found = true
					}
				}
				if !found {
					headers["ant-Content-Type"] = "application/json"
				}
			}
		} else if text, ok := input["bodyText"].(string); ok {
			body = text
		}
		switch req.ActionID {
		case "scrapingant.scrape_with_extended_json_output":
			path = "/extended"
		case "scrapingant.extract_content_as_markdown":
			path = "/markdown"
		default:
			path = "/extract"
			properties, err := providers.ProviderInputString(input, "extractProperties")
			if err != nil {
				return nil, err
			}
			query.Set("extract_properties", properties)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	timeout := scrapingantDefaultTimeout
	if seconds, ok, err := providers.ProviderOptionalInt(input, "timeout"); err == nil && ok {
		if candidate := time.Duration(seconds)*time.Second + 10*time.Second; candidate > timeout {
			timeout = candidate
		}
	}
	var payload any
	if body != "" {
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, RawBody: body, Body: payload, Timeout: timeout,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(scrapingantUpstreamError(raw, status, secret), secret)
	}
	return providers.ProviderJSONValue(raw)
}

func scrapingantValidateInput(input map[string]any) error {
	method := providers.ProviderOptionalString(input, "method")
	if method == "" {
		method = http.MethodGet
	}
	if browser, ok, err := providers.OptionalBool(input, "browser"); err != nil {
		return err
	} else if ok && !browser {
		for _, key := range []string{"returnPageSource", "jsSnippet", "waitForSelector", "blockResource"} {
			if input[key] != nil {
				return contract.Errorf(contract.ErrInvalidInput, "%s requires browser=true.", key)
			}
		}
	}
	hasText, hasJSON := input["bodyText"] != nil, input["bodyJson"] != nil
	if hasText && hasJSON {
		return contract.Errorf(contract.ErrInvalidInput, "bodyText and bodyJson cannot be used together.")
	}
	if (hasText || hasJSON) && method == http.MethodGet {
		return contract.Errorf(contract.ErrInvalidInput, "GET requests cannot include bodyText or bodyJson.")
	}
	return nil
}

func scrapingantBuildQuery(query url.Values, input map[string]any, secret string) {
	query.Set("url", providers.ProviderOptionalString(input, "url"))
	if value, ok, err := providers.OptionalBool(input, "browser"); err == nil && ok {
		query.Set("browser", strconv.FormatBool(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "timeout"); err == nil && ok {
		query.Set("timeout", strconv.Itoa(value))
	}
	if value, ok, err := providers.OptionalBool(input, "returnPageSource"); err == nil && ok {
		query.Set("return_page_source", strconv.FormatBool(value))
	}
	if value := providers.ProviderOptionalString(input, "cookies"); value != "" {
		query.Set("cookies", value)
	}
	if value := providers.ProviderOptionalString(input, "jsSnippet"); value != "" {
		query.Set("js_snippet", base64.StdEncoding.EncodeToString([]byte(value)))
	}
	if value := providers.ProviderOptionalString(input, "proxyType"); value != "" {
		query.Set("proxy_type", value)
	}
	if value := providers.ProviderOptionalString(input, "proxyCountry"); value != "" {
		query.Set("proxy_country", strings.ToUpper(value))
	}
	if value := providers.ProviderOptionalString(input, "waitForSelector"); value != "" {
		query.Set("wait_for_selector", value)
	}
	if values, ok, err := providers.ProviderStringList(input, "blockResource"); err == nil && ok {
		for _, value := range values {
			query.Add("block_resource", value)
		}
	}
	_ = secret
}

func scrapingantUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "ScrapingAnt request failed"
	}
	if status == http.StatusConflict {
		status = http.StatusTooManyRequests
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
