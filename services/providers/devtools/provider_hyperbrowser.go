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

const hyperbrowserBaseURL = "https://api.hyperbrowser.ai"

// hyperbrowserExecutor implements Hyperbrowser web fetch, search and crawl actions.
type hyperbrowserExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHyperbrowserExecutor() *hyperbrowserExecutor {
	return &hyperbrowserExecutor{client: http.DefaultClient, baseURL: hyperbrowserBaseURL}
}

func (e *hyperbrowserExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var method, path string
	var body any
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "hyperbrowser.fetch_page":
		if _, err := providers.ProviderInputString(input, "url"); err != nil {
			return nil, err
		}
		if err := hyperbrowserValidateOptions(input); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/api/web/fetch", input
	case "hyperbrowser.search_web":
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return nil, err
		}
		if err := hyperbrowserValidateRanges(input, map[string][2]int{"page": {1, 10000}, "maxAgeSeconds": {0, 31536000}}); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/api/web/search", input
	case "hyperbrowser.start_web_crawl":
		if _, err := providers.ProviderInputString(input, "url"); err != nil {
			return nil, err
		}
		if err := hyperbrowserValidateOptions(input); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/api/web/crawl", input
	case "hyperbrowser.get_web_crawl_status":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/web/crawl/"+providers.JSEncode(id)+"/status"
	case "hyperbrowser.get_web_crawl_results":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		if err := hyperbrowserValidateRanges(input, map[string][2]int{"page": {0, 10000}, "batchSize": {1, 1000}}); err != nil {
			return nil, err
		}
		if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		if batchSize, ok, err := providers.ProviderOptionalInt(input, "batchSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("batchSize", strconv.Itoa(batchSize))
		}
		method, path = http.MethodGet, "/api/web/crawl/"+providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hyperbrowser", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := hyperbrowserPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, hyperbrowserMessage(payload, status)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hyperbrowser response must be an object.")
	}
	return record, nil
}

func hyperbrowserValidateOptions(input map[string]any) error {
	if stealth := providers.ProviderOptionalString(input, "stealth"); stealth != "" {
		switch stealth {
		case "none", "auto", "ultra":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "stealth must be none, auto or ultra.")
		}
	}
	return nil
}

func hyperbrowserValidateRanges(input map[string]any, ranges map[string][2]int) error {
	for field, bounds := range ranges {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return err
		}
		if ok && (value < bounds[0] || value > bounds[1]) {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be from %d to %d.", field, bounds[0], bounds[1])
		}
	}
	return nil
}

func hyperbrowserPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func hyperbrowserMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if details, ok := record["details"].(map[string]any); ok {
			if text, ok := details["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Hyperbrowser request failed with status " + strconv.Itoa(status)
}
