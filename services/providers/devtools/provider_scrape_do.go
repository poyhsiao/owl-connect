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
	scrapeDoBaseURL = "https://api.scrape.do"
	scrapeDoInfoURL = "https://api.scrape.do/info"
)

type scrapeDoExecutor struct {
	client  *http.Client
	baseURL string
	infoURL string
}

func NewScrapeDoExecutor() *scrapeDoExecutor {
	return &scrapeDoExecutor{client: http.DefaultClient, baseURL: scrapeDoBaseURL, infoURL: scrapeDoInfoURL}
}

func (e *scrapeDoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Scrape.do", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var target string
	query := url.Values{}
	query.Set("token", secret)
	timeout := 130 * time.Second
	switch req.ActionID {
	case "scrape_do.get_account_info":
		target = e.infoURL
	case "scrape_do.fetch_html", "scrape_do.fetch_json", "scrape_do.take_screenshot":
		target = strings.TrimRight(e.baseURL, "/") + "/"
		if _, err := providers.ProviderInputString(input, "url"); err != nil {
			return nil, err
		}
		scrapeDoCommonQuery(query, input)
		switch req.ActionID {
		case "scrape_do.fetch_json":
			query.Set("returnJSON", "true")
			for _, key := range []string{"showFrames", "showWebsocketRequests"} {
				if value, ok, err := providers.OptionalBool(input, key); err != nil {
					return nil, err
				} else if ok {
					query.Set(key, sanityBoolString(value))
				}
			}
		case "scrape_do.take_screenshot":
			fullPage, _, err := providers.OptionalBool(input, "fullPage")
			if err != nil {
				return nil, err
			}
			render := true
			if value, ok, err := providers.OptionalBool(input, "render"); err != nil {
				return nil, err
			} else if ok {
				render = value
			}
			query.Set("render", sanityBoolString(render))
			if fullPage {
				query.Set("fullScreenShot", "true")
			} else {
				query.Set("screenShot", "true")
			}
			if selector := providers.ProviderOptionalString(input, "selector"); selector != "" {
				query.Set("particularScreenShot", selector)
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "timeout"); err != nil {
			return nil, err
		} else if ok {
			if candidate := time.Duration(value+10) * time.Second; candidate > timeout {
				timeout = candidate
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target += "?" + query.Encode()
	var responseHeaders http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"accept": "*/*"},
		Timeout: timeout, ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(scrapeDoUpstreamError(raw, status, secret), secret)
	}
	headers := map[string]any{}
	for name, values := range responseHeaders {
		if len(values) > 0 {
			headers[name] = values[0]
		}
	}
	metadata := scrapeDoMetadata(responseHeaders, status, target)
	switch req.ActionID {
	case "scrape_do.get_account_info":
		payload, err := providers.ProviderJSONObject(raw, "Scrape.do")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{"account": payload}, nil
	case "scrape_do.fetch_html":
		return map[string]any{"content": string(raw), "statusCode": status, "headers": headers, "metadata": metadata}, nil
	case "scrape_do.fetch_json":
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Scrape.do returnJSON response returned invalid JSON."), secret)
		}
		return map[string]any{"data": payload, "statusCode": status, "headers": headers, "metadata": metadata}, nil
	default:
		return map[string]any{
			"imageBase64": base64.StdEncoding.EncodeToString(raw),
			"contentType": responseHeaders.Get("content-type"),
			"statusCode":  status, "headers": headers, "metadata": metadata,
		}, nil
	}
}

func scrapeDoCommonQuery(query url.Values, input map[string]any) {
	query.Set("url", providers.ProviderOptionalString(input, "url"))
	for _, key := range []string{"geoCode", "regionalGeoCode", "setCookies", "device", "output"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	for _, key := range []string{"sessionId", "timeout", "retryTimeout", "width", "height"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
	for _, key := range []string{
		"super", "customHeaders", "forwardHeaders", "disableRedirection", "disableRetry", "render", "blockResources",
	} {
		if value, ok, err := providers.OptionalBool(input, key); err == nil && ok {
			query.Set(key, sanityBoolString(value))
		}
	}
}

func scrapeDoMetadata(header http.Header, status int, finalURL string) map[string]any {
	var requestCost, remainingCredits any
	if value, err := strconv.Atoi(header.Get("scrape.do-request-cost")); err == nil {
		requestCost = value
	}
	if value, err := strconv.Atoi(header.Get("scrape.do-remaining-credits")); err == nil {
		remainingCredits = value
	}
	return map[string]any{
		"statusCode":       status,
		"requestCost":      requestCost,
		"remainingCredits": remainingCredits,
		"contentType":      header.Get("content-type"),
		"finalUrl":         finalURL,
	}
}

func scrapeDoUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		var payload map[string]any
		if json.Unmarshal(raw, &payload) == nil {
			message = providers.ProviderStringOrEmpty(payload["description"])
		}
	}
	if message == "" {
		text := strings.TrimSpace(string(raw))
		if len(text) > 300 {
			text = text[:300]
		}
		message = text
	}
	if message == "" {
		message = "Scrape.do request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
