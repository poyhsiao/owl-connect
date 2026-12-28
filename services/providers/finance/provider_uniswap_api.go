package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const uniswapapiAPIBaseURL = "https://trade-api.gateway.uniswap.org/v1"

type UniswapApiRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var uniswapapiRequiredFields = map[string][]string{
	"uniswap_api.check_approval": []string{"walletAddress", "token", "amount", "chainId"},
	"uniswap_api.create_swap":    []string{"quote"},
	"uniswap_api.get_quote":      []string{"type", "amount", "tokenInChainId", "tokenOutChainId", "tokenIn", "tokenOut", "swapper"},
}

var uniswapapiRoutes = map[string]UniswapApiRoute{
	"uniswap_api.check_approval": {
		Method: "POST",
		Path:   "/check_approval",
	},
	"uniswap_api.create_swap": {
		Method: "POST",
		Path:   "/swap",
	},
	"uniswap_api.get_quote": {
		Method: "POST",
		Path:   "/quote",
	},
}

type UniswapApiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUniswapapiExecutor() *UniswapApiExecutor {
	return &UniswapApiExecutor{client: http.DefaultClient, baseURL: uniswapapiAPIBaseURL}
}

func (e *UniswapApiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := uniswapapiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "uniswap_api", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range uniswapapiRequiredFields[req.ActionID] {
		if err := uniswapapiRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := uniswapapiRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := uniswapapiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := uniswapapiPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}

	headers := map[string]string{"accept": "application/json", "content-type": "application/json", "x-api-key": secret}
	if enableUniversalRouter, ok := input["enableUniversalRouter"].(bool); ok && enableUniversalRouter {
		headers["x-universal-router-version"] = "2.0"
	}
	if enablePermit2, ok := input["enablePermit2"].(bool); ok && !enablePermit2 {
		headers["x-permit2-disabled"] = "true"
	}

	var body any
	fields := map[string][]string{
		"uniswap_api.get_quote":      {"type", "amount", "tokenInChainId", "tokenOutChainId", "tokenIn", "tokenOut", "swapper", "recipient", "slippageTolerance", "autoSlippage", "routingPreference", "protocols", "urgency", "permitAmount", "spreadOptimization", "generatePermitAsTransaction"},
		"uniswap_api.check_approval": {"walletAddress", "token", "amount", "chainId", "urgency", "includeGasInfo", "tokenOut", "tokenOutChainId"},
		"uniswap_api.create_swap":    {"quote", "signature", "permitData", "refreshGasPrice", "simulateTransaction", "safetyMode", "deadline", "urgency"},
	}
	requestBody := map[string]any{}
	for _, key := range fields[req.ActionID] {
		if value, ok := input[key]; ok && value != nil {
			requestBody[key] = value
		}
	}
	body = requestBody

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "detail", "message", "error", "title")), secret)

	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "uniswap_api"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "uniswap_api"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func uniswapapiBuildBody(input map[string]any, route UniswapApiRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func uniswapapiRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func uniswapapiPathValue(input map[string]any, name string) (string, error) {
	if err := uniswapapiRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func uniswapapiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
