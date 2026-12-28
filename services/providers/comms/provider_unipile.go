package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const unipileAPIBaseURL = "https://api.unipile.com"

type UnipileRoute struct {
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

var unipileRequiredFields = map[string][]string{
	"unipile.get_account":        []string{"accountId"},
	"unipile.get_chat":           []string{"chatId"},
	"unipile.get_message":        []string{"messageId"},
	"unipile.list_accounts":      nil,
	"unipile.list_chat_messages": []string{"chatId"},
	"unipile.list_chats":         nil,
}

var unipileRoutes = map[string]UnipileRoute{
	"unipile.get_account": {
		Method:   "GET",
		Path:     "/api/v1/accounts/{accountId}",
		PathKeys: []string{"accountId"},
	},
	"unipile.get_chat": {
		Method:   "GET",
		Path:     "/api/v1/chats/{chatId}",
		PathKeys: []string{"chatId"},
		QueryMap: map[string]string{
			"account_id": "accountId",
		},
	},
	"unipile.get_message": {
		Method:   "GET",
		Path:     "/api/v1/messages/{messageId}",
		PathKeys: []string{"messageId"},
	},
	"unipile.list_accounts": {
		Method: "GET",
		Path:   "/api/v1/accounts",
		Query:  []string{"cursor", "limit"},
	},
	"unipile.list_chat_messages": {
		Method:   "GET",
		Path:     "/api/v1/chats/{chatId}/messages",
		PathKeys: []string{"chatId"},
		Query:    []string{"cursor", "before", "after", "limit"},
		QueryMap: map[string]string{
			"sender_id": "senderId",
		},
	},
	"unipile.list_chats": {
		Method: "GET",
		Path:   "/api/v1/chats",
		Query:  []string{"unread", "cursor", "before", "after", "limit"},
		QueryMap: map[string]string{
			"account_id":   "accountId",
			"account_type": "accountType",
		},
	},
}

type UnipileExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUnipileExecutor() *UnipileExecutor {
	return &UnipileExecutor{client: http.DefaultClient, baseURL: unipileAPIBaseURL}
}

func (e *UnipileExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := unipileRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "unipile", true)
	if err != nil {
		return nil, err
	}

	var credential struct {
		APIKey   string            `json:"apiKey"`
		Values   map[string]string `json:"values"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Unipile Connection credential must be JSON with an apiKey.")
	}
	dsn := strings.TrimSpace(credential.Values["dsn"])
	if dsn == "" {
		dsn = strings.TrimSpace(credential.Metadata["dsn"])
	}
	if dsn == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Unipile Connection credential needs a dsn.")
	}
	dsn = strings.TrimPrefix(strings.TrimPrefix(dsn, "https://"), "http://")
	dsn = strings.Split(dsn, "/")[0]
	if dsn == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Unipile Connection credential needs a valid dsn.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range unipileRequiredFields[req.ActionID] {
		if err := unipileRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := unipileRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := unipilePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := unipilePathValue(input, key)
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

	target := strings.TrimRight("https://"+dsn, "/") + path
	if e.baseURL != "" && e.baseURL != unipileAPIBaseURL {
		target = strings.TrimRight(e.baseURL, "/") + path
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "X-API-KEY": "" + secret}

	body, err := unipileBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(unipileStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "unipile"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "unipile"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func unipileBuildBody(input map[string]any, route UnipileRoute, secret string) (any, error) {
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

func unipileRequireField(input map[string]any, name string) error {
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

func unipilePathValue(input map[string]any, name string) (string, error) {
	if err := unipileRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func unipileStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
