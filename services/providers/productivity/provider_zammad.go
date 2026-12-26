package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zammadAPIBaseURL = "https://zammad.example.com"

type ZammadRoute struct {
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

var zammadRequiredFields = map[string][]string{
	"zammad.create_ticket":         []string{"title", "group", "customer", "body"},
	"zammad.create_ticket_article": []string{"ticketId", "body"},
	"zammad.get_current_user":      nil,
	"zammad.get_ticket":            []string{"ticketId"},
	"zammad.list_ticket_articles":  nil,
	"zammad.list_tickets":          nil,
	"zammad.search_tickets":        []string{"query"},
	"zammad.search_users":          []string{"query"},
	"zammad.update_ticket":         []string{"ticketId"},
}

var zammadRoutes = map[string]ZammadRoute{
	"zammad.create_ticket": {
		Method: "POST",
		Path:   "/api/v1/tickets",
	},
	"zammad.create_ticket_article": {
		Method: "POST",
		Path:   "/api/v1/ticket_articles",
	},
	"zammad.get_current_user": {
		Method: "GET",
		Path:   "/api/v1/users/me",
	},
	"zammad.get_ticket": {
		Method:   "GET",
		Path:     "/api/v1/tickets/{ticketId}",
		PathKeys: []string{"ticketId"},
		Query:    []string{"expand"},
	},
	"zammad.list_ticket_articles": {
		Method:   "GET",
		Path:     "/api/v1/ticket_articles/by_ticket/{ticketId}",
		PathKeys: []string{"ticketId"},
	},
	"zammad.list_tickets": {
		Method: "GET",
		Path:   "/api/v1/tickets",
		Query:  []string{"page", "expand"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"zammad.search_tickets": {
		Method: "GET",
		Path:   "/api/v1/tickets/search",
		Query:  []string{"query", "page", "expand"},
		QueryMap: map[string]string{
			"order_by": "orderBy",
			"per_page": "perPage",
			"sort_by":  "sortBy",
		},
	},
	"zammad.search_users": {
		Method: "GET",
		Path:   "/api/v1/users/search",
		Query:  []string{"query", "page", "expand"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"zammad.update_ticket": {
		Method:   "PUT",
		Path:     "/api/v1/tickets/{ticketId}",
		PathKeys: []string{"ticketId"},
	},
}

type ZammadExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZammadExecutor() *ZammadExecutor {
	return &ZammadExecutor{client: http.DefaultClient, baseURL: zammadAPIBaseURL}
}

func (e *ZammadExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zammadRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "zammad", true)
	if err != nil {
		return nil, err
	}

	var credential struct {
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Zammad Connection credential must be JSON.")
	}
	base := e.baseURL
	if configured := strings.TrimRight(strings.TrimSpace(credential.Values["baseUrl"]), "/"); configured != "" {
		base = configured
	} else if base == zammadAPIBaseURL {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Zammad Connection credential needs a baseUrl.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zammadRequiredFields[req.ActionID] {
		if err := zammadRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zammadRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zammadPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zammadPathValue(input, key)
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

	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Token token=" + secret}

	body, err := zammadActionBody(req.ActionID, input)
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
		return nil, providers.ProviderRedactError(zammadStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "zammad"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "zammad"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zammadBuildBody(input map[string]any, route ZammadRoute, secret string) (any, error) {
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

func zammadRequireField(input map[string]any, name string) error {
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

func zammadPathValue(input map[string]any, name string) (string, error) {
	if err := zammadRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zammadStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func zammadActionBody(action string, input map[string]any) (any, error) {
	payload := map[string]any{}
	switch action {
	case "zammad.create_ticket":
		article := map[string]any{
			"body": input["body"], "type": "note", "content_type": "text/plain", "internal": false,
		}
		for _, key := range []string{"articleType", "contentType", "internal", "subject", "sender"} {
			if v, ok := input[key]; ok && v != nil {
				name := key
				switch key {
				case "articleType":
					name = "type"
				case "contentType":
					name = "content_type"
				}
				article[name] = v
			}
		}
		for key, value := range input {
			switch key {
			case "body", "articleType", "contentType", "internal", "subject", "sender":
			default:
				payload[key] = value
			}
		}
		payload["article"] = article
	case "zammad.create_ticket_article":
		payload["ticket_id"] = input["ticketId"]
		for key, value := range input {
			switch key {
			case "ticketId", "articleType", "contentType":
			default:
				payload[key] = value
			}
		}
		if v, ok := input["articleType"]; ok && v != nil {
			payload["type"] = v
		} else {
			payload["type"] = "note"
		}
		if v, ok := input["contentType"]; ok && v != nil {
			payload["content_type"] = v
		} else {
			payload["content_type"] = "text/plain"
		}
	default:
		for _, key := range []string{"title", "group", "customer", "owner", "priority", "state"} {
			if v, ok := input[key]; ok && v != nil {
				payload[key] = v
			}
		}
		if v, ok := input["pendingTime"]; ok && v != nil {
			payload["pending_time"] = v
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}
