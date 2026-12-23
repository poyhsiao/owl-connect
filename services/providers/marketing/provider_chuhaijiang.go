package marketing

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

const chuhaijiangBaseURL = "https://openapi.gateway.chuhaijiang.com"

// chuhaijiangExecutor implements the TikTok Shop data actions of Chuhaijiang.
type chuhaijiangExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChuhaijiangExecutor() *chuhaijiangExecutor {
	return &chuhaijiangExecutor{client: http.DefaultClient, baseURL: chuhaijiangBaseURL}
}

func (e *chuhaijiangExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "chuhaijiang.search_products", "chuhaijiang.get_product",
		"chuhaijiang.list_product_creators", "chuhaijiang.list_product_videos",
		"chuhaijiang.list_product_lives", "chuhaijiang.list_product_reviews",
		"chuhaijiang.list_similar_products", "chuhaijiang.list_top_selling_products",
		"chuhaijiang.list_most_promoted_products", "chuhaijiang.list_new_arrival_products":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chuhaijiang", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	input := req.Input
	query := url.Values{}
	path := ""
	switch req.ActionID {
	case "chuhaijiang.search_products":
		if err := chuhaijiangSort(query, input); err != nil {
			return nil, err
		}
		chuhaijiangAppendQuery(query, input, "sort_field", "sort_direction")
		path = "/open/v1/products/search"
	case "chuhaijiang.get_product":
		productID, err := providers.ProviderInputString(input, "product_id")
		if err != nil {
			return nil, err
		}
		path = "/open/v1/products/" + providers.JSEncode(productID)
		chuhaijiangAppendQuery(query, input, "product_id", "include")
		if include, ok := input["include"].([]any); ok {
			parts := make([]string, 0, len(include))
			for _, item := range include {
				if value := providers.ProviderStringValue(item); value != "" {
					parts = append(parts, value)
				}
			}
			query.Set("include", strings.Join(parts, ","))
		}
	case "chuhaijiang.list_product_creators", "chuhaijiang.list_product_videos",
		"chuhaijiang.list_product_lives", "chuhaijiang.list_product_reviews",
		"chuhaijiang.list_similar_products":
		productID, err := providers.ProviderInputString(input, "product_id")
		if err != nil {
			return nil, err
		}
		resource := map[string]string{
			"chuhaijiang.list_product_creators": "creators",
			"chuhaijiang.list_product_videos":   "videos",
			"chuhaijiang.list_product_lives":    "lives",
			"chuhaijiang.list_product_reviews":  "reviews",
			"chuhaijiang.list_similar_products": "similar",
		}[req.ActionID]
		path = "/open/v1/products/" + providers.JSEncode(productID) + "/" + resource
		chuhaijiangAppendQuery(query, input, "product_id")
	default: // rankings
		ranking := map[string]string{
			"chuhaijiang.list_top_selling_products":   "top-selling",
			"chuhaijiang.list_most_promoted_products": "most-promoted",
			"chuhaijiang.list_new_arrival_products":   "new-arrivals",
		}[req.ActionID]
		if err := chuhaijiangSort(query, input); err != nil {
			return nil, err
		}
		chuhaijiangAppendQuery(query, input, "sort_field", "sort_direction")
		path = "/open/v1/products/rankings/" + ranking
	}

	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONObject(raw, "Chuhaijiang")
	if strings.TrimSpace(string(raw)) == "" {
		parseErr = contract.Errorf(contract.ErrProviderRequest, "Chuhaijiang returned an empty response.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(chuhaijiangStatus(status), providers.ProviderRedactKey("Chuhaijiang request failed", secret))
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	normalized, err := chuhaijiangNormalize(payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID != "chuhaijiang.get_product" {
		return normalized, nil
	}
	items, _ := normalized["items"].([]any)
	if len(items) == 0 {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Chuhaijiang product response omitted product")
	}
	out := map[string]any{"product": items[0], "requestId": normalized["requestId"]}
	if usage, ok := normalized["usage"]; ok {
		out["usage"] = usage
	}

	return out, nil
}

func chuhaijiangStatus(status int) int {
	if status < 100 {
		return http.StatusBadGateway
	}

	return status
}

func chuhaijiangSort(query url.Values, input map[string]any) error {
	direction, hasDirection := input["sort_direction"]
	field, hasField := input["sort_field"]
	if hasDirection && direction != nil && (!hasField || field == nil) {
		return contract.Errorf(contract.ErrInvalidInput, "sort_field is required with sort_direction")
	}
	if !hasField || field == nil {
		return nil
	}
	value := providers.ProviderStringValue(field)
	if direction == nil {
		value += ":desc"
	} else {
		value += ":" + providers.ProviderStringValue(direction)
	}
	query.Set("sort", value)

	return nil
}

// chuhaijiangAppendQuery copies present input fields into query parameters.
func chuhaijiangAppendQuery(query url.Values, input map[string]any, skip ...string) {
	skipped := make(map[string]bool, len(skip))
	for _, name := range skip {
		skipped[name] = true
	}
	for name, value := range input {
		if skipped[name] || value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			query.Set(name, strings.Join(parts, ","))
			continue
		}
		query.Set(name, chuhaijiangQueryValue(value))
	}
}

func chuhaijiangQueryValue(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return providers.ProviderStringValue(value)
	}
}

func chuhaijiangNormalize(payload map[string]any) (map[string]any, error) {
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Chuhaijiang returned an invalid list payload")
	}
	items, ok := data["items"].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Chuhaijiang returned an invalid list payload")
	}
	out := map[string]any{
		"items":      items,
		"totalCount": data["total_count"],
		"requestId":  payload["request_id"],
	}
	if usage, ok := payload["usage"].(map[string]any); ok {
		out["usage"] = map[string]any{
			"creditsCost":    usage["credits_cost"],
			"creditsBalance": usage["credits_balance"],
		}
	}

	return out, nil
}

type chuhaijiangProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewChuhaijiangProxy() *chuhaijiangProxy {
	return &chuhaijiangProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{
				"X-API-Key":  apiKey,
				"accept":     "application/json",
				"user-agent": providers.ProviderUserAgent,
			}
		},
	}}
}

func (p *chuhaijiangProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Chuhaijiang")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": chuhaijiangBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chuhaijiang Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
