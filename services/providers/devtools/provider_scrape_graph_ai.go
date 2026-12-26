package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const scrapeGraphAIBaseURL = "https://v2-api.scrapegraphai.com"

type scrapeGraphAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewScrapeGraphAIExecutor() *scrapeGraphAIExecutor {
	return &scrapeGraphAIExecutor{client: http.DefaultClient, baseURL: scrapeGraphAIBaseURL}
}

func (e *scrapeGraphAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ScrapeGraphAI", providers.APIKeyHeader("SGAI-APIKEY", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	query := url.Values{}
	var path string
	var body map[string]any
	switch req.ActionID {
	case "scrape_graph_ai.scrape":
		method = http.MethodPost
		path = "/api/scrape"
		body = input
	case "scrape_graph_ai.extract":
		sources := 0
		for _, key := range []string{"url", "html", "markdown"} {
			if input[key] != nil {
				sources++
			}
		}
		if sources != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of url, html, or markdown is required.")
		}
		method = http.MethodPost
		path = "/api/extract"
		body = input
	case "scrape_graph_ai.search":
		if input["schema"] != nil && input["prompt"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "schema requires prompt.")
		}
		method = http.MethodPost
		path = "/api/search"
		body = input
	case "scrape_graph_ai.list_history":
		path = "/api/history"
		for _, key := range []string{"page", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
		if value := providers.ProviderOptionalString(input, "service"); value != "" {
			query.Set("service", value)
		}
	case "scrape_graph_ai.get_history":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/history/" + providers.JSEncode(id)
	case "scrape_graph_ai.get_credits":
		path = "/api/credits"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"SGAI-APIKEY": secret, "accept": "application/json"}
	var payload any
	if method == http.MethodPost {
		headers["content-type"] = "application/json"
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: payload, Timeout: time.Minute,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(scrapeGraphAIUpstreamError(raw, status, secret), secret)
	}
	return providers.ProviderJSONValue(raw)
}

func scrapeGraphAIUpstreamError(raw []byte, status int, secret string) error {
	message := ""
	var payload map[string]any
	if json.Unmarshal(raw, &payload) == nil {
		if nested, ok := payload["error"].(map[string]any); ok {
			message = providers.ProviderStringOrEmpty(nested["message"])
		}
	}
	if message == "" {
		message = providers.ProviderExtractErrorMessage(raw)
	}
	if message == "" {
		message = "ScrapeGraphAI request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
