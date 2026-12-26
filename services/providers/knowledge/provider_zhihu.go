package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zhihuAPIBaseURL = "https://developer.zhihu.com"

type ZhihuRoute struct {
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

var zhihuRequiredFields = map[string][]string{
	"zhihu.favlist_contents":      []string{"favlistUrlToken"},
	"zhihu.get_pdf_parse":         nil,
	"zhihu.get_ppt_generation":    nil,
	"zhihu.global_search":         []string{"query"},
	"zhihu.hot_list":              nil,
	"zhihu.knowledge_base_items":  []string{"knowledgeBaseId"},
	"zhihu.knowledge_bases":       nil,
	"zhihu.knowledge_file_upload": []string{"fileUrl", "fileName"},
	"zhihu.knowledge_search":      nil,
	"zhihu.submit_pdf_parse":      []string{"fileUrl", "fileName"},
	"zhihu.submit_ppt_generation": []string{"resourceUrl", "numPages"},
	"zhihu.user_collections":      nil,
	"zhihu.user_contents":         []string{"contentType"},
	"zhihu.user_favlists":         nil,
	"zhihu.user_followees":        nil,
	"zhihu.zhida":                 nil,
	"zhihu.zhihu_search":          []string{"query"},
}

var zhihuRoutes = map[string]ZhihuRoute{
	"zhihu.favlist_contents": {
		Method: "GET",
		Path:   "/api/v1/user/favlist_contents",
		QueryMap: map[string]string{
			"FavlistUrlToken": "favlistUrlToken",
			"Limit":           "limit",
			"Offset":          "offset",
		},
	},
	"zhihu.get_pdf_parse": {
		Method:   "GET",
		Path:     "/api/v1/pdf-parse/tasks/{taskId}",
		PathKeys: []string{"taskId"},
	},
	"zhihu.get_ppt_generation": {
		Method:   "GET",
		Path:     "/api/v1/ppt-generation/tasks/{taskId}",
		PathKeys: []string{"taskId"},
	},
	"zhihu.global_search": {
		Method: "GET",
		Path:   "/api/v1/content/global_search",
		QueryMap: map[string]string{
			"Count":    "count",
			"Filter":   "filter",
			"Query":    "query",
			"SearchDB": "searchDB",
		},
	},
	"zhihu.hot_list": {
		Method: "GET",
		Path:   "/api/v1/content/hot_list",
		QueryMap: map[string]string{
			"Limit": "limit",
		},
	},
	"zhihu.knowledge_base_items": {
		Method:   "GET",
		Path:     "/api/v1/knowledge/bases/{knowledgeBaseId}/items",
		PathKeys: []string{"knowledgeBaseId"},
		QueryMap: map[string]string{
			"Cursor": "cursor",
			"Limit":  "limit",
		},
	},
	"zhihu.knowledge_bases": {
		Method: "GET",
		Path:   "/api/v1/knowledge/bases",
		QueryMap: map[string]string{
			"Scope": "scope",
		},
	},
	"zhihu.knowledge_file_upload": {
		Method: "POST",
		Path:   "/api/v1/knowledge/files",
		Body:   []string{"fileUrl", "fileName", "knowledgeBaseId"},
	},
	"zhihu.knowledge_search": {
		Method: "POST",
		Path:   "/api/v1/knowledge/search",
		BodyMap: map[string]string{
			"KnowledgeBaseIDs": "knowledgeBaseIds",
			"Limit":            "limit",
			"Query":            "query",
			"RecallScopes":     "recallScopes",
		},
	},
	"zhihu.submit_pdf_parse": {
		Method: "POST",
		Path:   "/api/v1/pdf-parse/tasks",
		Body:   []string{"fileUrl", "fileName", "idempotencyKey"},
	},
	"zhihu.submit_ppt_generation": {
		Method: "POST",
		Path:   "/api/v1/ppt-generation/tasks",
		Body:   []string{"idempotencyKey"},
		BodyMap: map[string]string{
			"num_pages":    "numPages",
			"resource_url": "resourceUrl",
		},
	},
	"zhihu.user_collections": {
		Method: "GET",
		Path:   "/api/v1/user/collections",
		QueryMap: map[string]string{
			"Limit": "limit",
		},
	},
	"zhihu.user_contents": {
		Method: "GET",
		Path:   "/api/v1/user/contents",
		QueryMap: map[string]string{
			"ContentType": "contentType",
			"Limit":       "limit",
			"Offset":      "offset",
			"SortField":   "sortField",
			"SortOrder":   "sortOrder",
		},
	},
	"zhihu.user_favlists": {
		Method: "GET",
		Path:   "/api/v1/user/favlists",
		QueryMap: map[string]string{
			"Limit": "limit",
		},
	},
	"zhihu.user_followees": {
		Method: "GET",
		Path:   "/api/v1/user/followees",
		QueryMap: map[string]string{
			"Limit":  "limit",
			"Offset": "offset",
		},
	},
	"zhihu.zhida": {
		Method:    "POST",
		Path:      "/v1/chat/completions",
		Body:      []string{"model", "messages"},
		FixedBody: map[string]any{"stream": false},
	},
	"zhihu.zhihu_search": {
		Method: "GET",
		Path:   "/api/v1/content/zhihu_search",
		QueryMap: map[string]string{
			"Count": "count",
			"Query": "query",
		},
	},
}

type ZhihuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZhihuExecutor() *ZhihuExecutor {
	return &ZhihuExecutor{client: http.DefaultClient, baseURL: zhihuAPIBaseURL}
}

func (e *ZhihuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zhihuRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "zhihu", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zhihuRequiredFields[req.ActionID] {
		if err := zhihuRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zhihuRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "zhihu.knowledge_search" {
		ids, _, _ := providers.ProviderStringList(input, "knowledgeBaseIds")
		scopes, _, _ := providers.ProviderStringList(input, "recallScopes")
		if len(ids) == 0 && len(scopes) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "knowledgeBaseIds or recallScopes must contain at least one value.")
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zhihuPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zhihuPathValue(input, key)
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

	headers := map[string]string{"accept": "application/json", "content-type": "application/json", "authorization": "Bearer " + secret}
	if idempotencyKey := providers.ProviderStringOrEmpty(input["idempotencyKey"]); idempotencyKey != "" {
		headers["idempotency-key"] = idempotencyKey
	}

	body, err := zhihuBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "zhihu"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "zhihu"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zhihuBuildBody(input map[string]any, route ZhihuRoute, secret string) (any, error) {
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

func zhihuRequireField(input map[string]any, name string) error {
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

func zhihuPathValue(input map[string]any, name string) (string, error) {
	if err := zhihuRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zhihuStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
