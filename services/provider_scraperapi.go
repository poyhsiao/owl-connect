package services

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const scraperapiBaseURL = "https://api.scraperapi.com"

// scraperapiExecutor implements the ScraperAPI scraping actions.
type scraperapiExecutor struct {
	client  *http.Client
	baseURL string
}

func newScraperapiExecutor() *scraperapiExecutor {
	return &scraperapiExecutor{client: http.DefaultClient, baseURL: scraperapiBaseURL}
}

func (e *scraperapiExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "ScraperAPI", apiKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	path := "/"
	method := http.MethodGet
	rawBody := ""
	headers := map[string]string{"accept": "*/*"}
	params := url.Values{}
	switch req.ActionID {
	case "scraperapi.scrape_url", "scraperapi.submit_url":
		target, err := providerInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		parsed, parseErr := url.Parse(target)
		if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, runtimeErr(ErrInvalidInput, "url must be a public http(s) URL.")
		}
		params.Set("url", target)
		for name, field := range map[string]string{
			"render":            "render",
			"premium":           "premium",
			"ultra_premium":     "ultraPremium",
			"session_number":    "sessionNumber",
			"wait_for_selector": "waitForSelector",
			"keep_headers":      "keepHeaders",
			"device_type":       "deviceType",
			"output_format":     "outputFormat",
			"follow_redirect":   "followRedirect",
		} {
			if value, ok := req.Input[field].(bool); ok && name != "session_number" {
				params.Set(name, strconv.FormatBool(value))
			}
		}
		if value := providerOptionalString(req.Input, "countryCode"); value != "" {
			params.Set("country_code", value)
		}
		if session, ok, err := providerOptionalInt(req.Input, "sessionNumber"); err != nil {
			return nil, err
		} else if ok {
			params.Set("session_number", strconv.Itoa(session))
		}
		render, _ := req.Input["render"].(bool)
		premium, _ := req.Input["premium"].(bool)
		ultraPremium, _ := req.Input["ultraPremium"].(bool)
		waitForSelector := providerOptionalString(req.Input, "waitForSelector")
		keepHeaders, hasKeepHeaders := req.Input["keepHeaders"].(bool)
		customHeaders, hasCustomHeaders := req.Input["customHeaders"].(map[string]any)
		if premium && ultraPremium {
			return nil, runtimeErr(ErrInvalidInput, "premium and ultraPremium cannot both be true.")
		}
		if params.Get("session_number") != "" && (premium || ultraPremium) {
			return nil, runtimeErr(ErrInvalidInput, "sessionNumber cannot be combined with premium or ultraPremium.")
		}
		if waitForSelector != "" && !render {
			return nil, runtimeErr(ErrInvalidInput, "waitForSelector requires render to be true.")
		}
		if hasCustomHeaders && hasKeepHeaders && !keepHeaders {
			return nil, runtimeErr(ErrInvalidInput, "customHeaders requires keepHeaders to be true or omitted.")
		}
		if hasCustomHeaders {
			for name, value := range customHeaders {
				if text, ok := value.(string); ok {
					headers[name] = text
				}
			}
			if !hasKeepHeaders {
				params.Set("keep_headers", "true")
			}
		}
		if req.ActionID == "scraperapi.submit_url" {
			methodText := providerOptionalString(req.Input, "method")
			if methodText != "POST" && methodText != "PUT" {
				return nil, runtimeErr(ErrInvalidInput, "method must be POST or PUT.")
			}
			method = methodText
			rawBody, err = providerInputString(req.Input, "body")
			if err != nil {
				return nil, err
			}
			contentType := providerOptionalString(req.Input, "contentType")
			if contentType == "" {
				contentType = "application/json"
			}
			headers["content-type"] = contentType
		}
	case "scraperapi.get_account_usage":
		path = "/account"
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
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, scraperapiErrorMessage(raw))
	}
	if req.ActionID == "scraperapi.get_account_usage" {
		payload, err := providerJSONValue(raw)
		if err != nil {
			return nil, err
		}
		usage, ok := payload.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "ScraperAPI account usage response must be a JSON object.")
		}

		return map[string]any{"usage": usage}, nil
	}

	return map[string]any{
		"body": string(raw),
		"metadata": map[string]any{
			"statusCode":  status,
			"contentType": nullableString(responseHeaders.Get("content-type")),
		},
		"headers": headerObject(responseHeaders),
	}, nil
}

func scraperapiErrorMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	if payload, err := providerJSONValue(raw); err == nil {
		if object, ok := payload.(map[string]any); ok {
			for _, field := range []string{"message", "error", "detail"} {
				if message := stringOrEmpty(object[field]); message != "" {
					return message
				}
			}
		}
	}
	if len(text) > 300 {
		return text[:300] + "..."
	}

	return text
}
