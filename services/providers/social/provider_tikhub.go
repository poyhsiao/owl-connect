package social

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tikhubBaseURL = "https://api.tikhub.io"

type tikhubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTikHubExecutor() *tikhubExecutor {
	return &tikhubExecutor{client: http.DefaultClient, baseURL: tikhubBaseURL}
}

func (e *tikhubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TikHub", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	switch req.ActionID {
	case "tikhub.discover_endpoints":
		return e.discoverEndpoints(ctx, input, auth, secret)
	case "tikhub.invoke_endpoint":
		return e.invokeEndpoint(ctx, input, auth, secret)
	}

	var path, key string
	query := url.Values{}
	switch req.ActionID {
	case "tikhub.get_user_daily_usage":
		path, key = "/api/v1/tikhub/user/get_user_daily_usage", "usage"
	case "tikhub.get_user_info":
		path, key = "/api/v1/tikhub/user/get_user_info", "userInfo"
	case "tikhub.get_all_endpoints_info":
		path, key = "/api/v1/tikhub/user/get_all_endpoints_info", "endpoints"
	case "tikhub.get_endpoint_info":
		endpoint, err := providers.ProviderInputString(input, "endpoint")
		if err != nil {
			return nil, err
		}
		path, key = "/api/v1/tikhub/user/get_endpoint_info", "endpointInfo"
		query.Set("endpoint", endpoint)
	case "tikhub.calculate_price":
		endpoint, err := providers.ProviderInputString(input, "endpoint")
		if err != nil {
			return nil, err
		}
		requestPerDay := 1
		if value, ok, err := providers.ProviderOptionalInt(input, "requestPerDay"); err != nil {
			return nil, err
		} else if ok {
			requestPerDay = value
		}
		path, key = "/api/v1/tikhub/user/calculate_price", "price"
		query.Set("endpoint", endpoint)
		query.Set("request_per_day", strconv.Itoa(requestPerDay))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.APIKeyCall(ctx, e.client, "TikHub", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: providers.ProviderURL(e.baseURL, path, query),
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TikHub response must be an object.")
	}
	if code, ok, _ := providers.ProviderOptionalNumber(record, "code"); ok && !tikhubSuccessCode(code) {
		message := providers.ProviderErrorMessage(record)
		if message == "" {
			message = "TikHub request failed"
		}
		return nil, providers.ProviderRedactError(tikhubStatusError(0, message), secret)
	}
	out := map[string]any{"envelope": tikhubEnvelope(record), "raw": record}
	if key == "userInfo" {
		apiKey, _ := record["api_key_data"].(map[string]any)
		if apiKey == nil {
			if data, ok := record["data"].(map[string]any); ok {
				apiKey, _ = data["api_key_data"].(map[string]any)
			}
		}
		user, _ := record["user_data"].(map[string]any)
		if user == nil {
			if data, ok := record["data"].(map[string]any); ok {
				user, _ = data["user_data"].(map[string]any)
			}
		}
		scopes := []any{}
		if apiKey != nil {
			if list, ok := apiKey["api_key_scopes"].([]any); ok {
				scopes = list
			}
		}
		out["apiKey"] = apiKey
		out["user"] = user
		out["scopes"] = scopes
	} else if key == "usage" {
		items, _ := record["data"].([]any)
		if items == nil {
			items = []any{}
		}
		usage := make([]any, 0, len(items))
		for _, item := range items {
			if obj, ok := item.(map[string]any); ok {
				usage = append(usage, obj)
			}
		}
		out["usage"] = usage
		out["rawData"] = record["data"]
	} else {
		out[key] = record["data"]
	}

	return out, nil
}

func tikhubSuccessCode(code float64) bool {
	return code == 0 || (code >= 200 && code < 300)
}

func tikhubEnvelope(record map[string]any) map[string]any {
	out := map[string]any{"code": record["code"], "requestId": record["request_id"], "message": record["message"], "router": record["router"], "params": record["params"]}
	for key, value := range out {
		if value == nil {
			delete(out, key)
		}
	}

	return out
}

func tikhubStatusError(status int, message string) error {
	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusUnauthorized, http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func (e *tikhubExecutor) invokeEndpoint(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	method, err := providers.ProviderInputString(input, "method")
	if err != nil {
		return nil, err
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method != http.MethodGet && method != http.MethodPost {
		return nil, contract.Errorf(contract.ErrInvalidInput, "method must be GET or POST.")
	}
	path, err := providers.ProviderInputString(input, "path")
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(path, "/api/v1/") || strings.Contains(path, "/tikhub/user/") ||
		strings.ContainsAny(path, "?#%\\ ") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "path is not an eligible TikHub API v1 endpoint.")
	}
	request, _, err := providers.ProviderOptionalObject(input, "request")
	if err != nil {
		return nil, err
	}
	pathValues, _, err := providers.ProviderOptionalObject(request, "path")
	if err != nil {
		return nil, err
	}
	resolved := path
	for placeholder, value := range pathValues {
		text, ok := value.(string)
		if !ok || text == "" || text == "." || text == ".." || strings.ContainsAny(text, "/\\?#% ") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "request.path.%s is invalid.", placeholder)
		}
		resolved = strings.ReplaceAll(resolved, "{"+placeholder+"}", providers.JSEncode(text))
	}
	if strings.Contains(resolved, "{") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "request.path is missing a placeholder value.")
	}
	query := url.Values{}
	if queryValues, _, err := providers.ProviderOptionalObject(request, "query"); err != nil {
		return nil, err
	} else {
		for key, value := range queryValues {
			if value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
	}
	var body any
	if method == http.MethodPost {
		if bodyValues, _, err := providers.ProviderOptionalObject(request, "body"); err != nil {
			return nil, err
		} else if bodyValues != nil {
			body = bodyValues
		}
	}
	call := providers.ProviderCall{
		Method: method, URL: providers.ProviderURL(e.baseURL, resolved, query), Body: body,
	}
	if body != nil {
		call.Headers = map[string]string{"content-type": "application/json"}
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "TikHub", auth, secret, call)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TikHub response must be an object.")
	}
	if code, ok, _ := providers.ProviderOptionalNumber(record, "code"); ok && !tikhubSuccessCode(code) {
		message := providers.ProviderErrorMessage(record)
		if message == "" {
			message = "TikHub request failed"
		}
		return nil, providers.ProviderRedactError(tikhubStatusError(0, message), secret)
	}

	return map[string]any{
		"method": method, "path": resolved, "status": http.StatusOK,
		"requestId": record["request_id"], "response": record,
	}, nil
}

func (e *tikhubExecutor) discoverEndpoints(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	limit := 10
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 || value > 20 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be an integer between 1 and 20.")
		}
		limit = value
	}
	category := strings.TrimSpace(providers.ProviderOptionalString(input, "category"))
	if category == "TikHub-User-API" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "TikHub account category is unavailable through dynamic discovery.")
	}
	queryText := strings.ToLower(strings.TrimSpace(providers.ProviderOptionalString(input, "query")))
	offset := 0
	if cursor := strings.TrimSpace(providers.ProviderOptionalString(input, "cursor")); cursor != "" {
		decoded, err := base64.StdEncoding.DecodeString(cursor)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "cursor is invalid.")
		}
		offset, err = strconv.Atoi(string(decoded))
		if err != nil || offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "cursor is invalid.")
		}
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "TikHub", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: e.baseURL + "/openapi.json",
	})
	if err != nil {
		return nil, err
	}
	doc, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TikHub OpenAPI document must be an object.")
	}
	paths, _ := doc["paths"].(map[string]any)
	eligible := make([]any, 0)
	for path, rawItem := range paths {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		for _, method := range []string{"GET", "POST"} {
			operation, ok := item[strings.ToLower(method)].(map[string]any)
			if !ok {
				continue
			}
			endpointCategory, _ := operation["x-category"].(string)
			if endpointCategory == "" {
				endpointCategory, _ = operation["category"].(string)
			}
			if category != "" && endpointCategory != category {
				continue
			}
			if queryText != "" && !strings.Contains(strings.ToLower(path+endpointCategory+providers.ProviderOptionalString(operation, "summary")), queryText) {
				continue
			}
			if !strings.HasPrefix(path, "/api/v1/") || strings.Contains(path, "/tikhub/user/") {
				continue
			}
			eligible = append(eligible, map[string]any{
				"method": method, "path": path, "category": endpointCategory,
				"title": operation["summary"], "operationId": operation["operationId"],
			})
		}
	}
	end := offset + limit
	if end > len(eligible) {
		end = len(eligible)
	}
	page := []any{}
	if offset < len(eligible) {
		page = eligible[offset:end]
	}
	var nextCursor any
	if end < len(eligible) {
		nextCursor = base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(end)))
	}

	return map[string]any{"catalogVersion": doc["openapi"], "endpoints": page, "nextCursor": nextCursor, "stale": false}, nil
}
