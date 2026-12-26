package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mrScraperAPIBaseURL = "https://api.mrscraper.com/"

var (
	mrScraperActionNames = map[string]bool{
		"mrscraper.fetch_html":      true,
		"mrscraper.scrape_json":     true,
		"mrscraper.scrape_listing":  true,
		"mrscraper.scrape_markdown": true,
		"mrscraper.scrape_sitemap":  true,
	}
	mrScraperBodyKeys = map[string]bool{
		"url": true, "prompt": true, "maxPages": true, "maxDepth": true, "limit": true,
		"includePatterns": true, "excludePatterns": true, "tokenCap": true, "maxRetries": true,
	}
)

type mrScraperExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMrScraperExecutor() *mrScraperExecutor {
	return &mrScraperExecutor{client: http.DefaultClient, baseURL: mrScraperAPIBaseURL}
}

func (e *mrScraperExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !mrScraperActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MrScraper", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	if _, err := providers.ProviderInputString(req.Input, "url"); err != nil {
		return nil, err
	}

	html := req.ActionID == "mrscraper.fetch_html"
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	body := map[string]any{}
	for key, value := range req.Input {
		if value == nil {
			continue
		}
		if !html && mrScraperBodyKeys[key] {
			body[key] = value
		} else {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	if html {
		query.Set("html", "true")
	}
	if req.ActionID == "mrscraper.scrape_markdown" {
		query.Set("markdown", "true")
	}
	switch req.ActionID {
	case "mrscraper.scrape_json":
		body["agent"] = "general"
	case "mrscraper.scrape_listing":
		body["agent"] = "listing"
		query.Set("super", "true")
	case "mrscraper.scrape_sitemap":
		body["agent"] = "map"
	}

	method := http.MethodPost
	accept := "application/json"
	if html {
		method = http.MethodGet
		accept = "text/html"
	}
	headers := map[string]string{"accept": accept, "content-type": "application/json", "x-api-token": secret}
	target := e.baseURL + "?" + query.Encode()
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if html && status >= 200 && status < 300 && !strings.Contains(responseHeader.Get("content-type"), "application/json") {
		return map[string]any{"html": string(raw)}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "MrScraper")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := mrScraperErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if message := providers.ProviderOptionalString(payload, "message"); message != "" {
		if flag, ok := payload["error"]; ok && flag != nil && flag != false && flag != "" {
			return nil, providers.ProviderRedactError(
				contract.Errorf(contract.ErrProviderRequest, "%s", providers.ProviderRedactKey(message, secret)), secret,
			)
		}
	}
	if html {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "MrScraper returned JSON instead of HTML."), secret)
	}

	return payload, nil
}

func mrScraperErrorMessage(payload map[string]any, status int) string {
	if message := providers.ProviderOptionalString(payload, "message"); message != "" {
		return message
	}
	if errText := providers.ProviderOptionalString(payload, "error"); errText != "" {
		return errText
	}

	return "MrScraper request failed with HTTP " + strconv.Itoa(status)
}
