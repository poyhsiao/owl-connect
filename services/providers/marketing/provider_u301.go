package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const u301APIBaseURL = "https://api.u301.com"

type U301Route struct {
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

var u301RequiredFields = map[string][]string{
	"u301.delete_link":  []string{"shortlink"},
	"u301.list_domains": nil,
	"u301.shorten_link": []string{"url"},
}

var u301Routes = map[string]U301Route{
	"u301.delete_link": {
		Method:   "DELETE",
		Path:     "/v3/shorten/{shortlink}",
		PathKeys: []string{"shortlink"},
	},
	"u301.list_domains": {
		Method: "GET",
		Path:   "/v3/shorten/domains",
	},
	"u301.shorten_link": {
		Method: "POST",
		Path:   "/v3/shorten/bulk",
		Body:   []string{"url", "domain", "slug", "reuseExisting", "password", "comment"},
	},
}

type U301Executor struct {
	client  *http.Client
	baseURL string
}

func NewU301Executor() *U301Executor {
	return &U301Executor{client: http.DefaultClient, baseURL: u301APIBaseURL}
}

func (e *U301Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := u301Routes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "u301", true)
	if err != nil {
		return nil, err
	}

	var credential struct {
		APIKey   string            `json:"apiKey"`
		Values   map[string]string `json:"values"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The U301 Connection credential must be JSON with an apiKey.")
	}
	workspaceID := strings.TrimSpace(credential.Values["workspaceId"])
	if workspaceID == "" {
		workspaceID = strings.TrimSpace(credential.Metadata["workspaceId"])
	}
	if workspaceID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The U301 Connection credential needs a workspaceId.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range u301RequiredFields[req.ActionID] {
		if err := u301RequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := u301RequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	if req.ActionID == "u301.delete_link" {
		shortlink := providers.ProviderOptionalString(input, "shortlink")
		parts := strings.SplitN(shortlink, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "shortlink must be in the form domain/slug.")
		}
		path = "/v3/shorten/" + strings.ReplaceAll(url.QueryEscape(parts[0]), "+", "%20") + "/" + strings.ReplaceAll(url.QueryEscape(parts[1]), "+", "%20")
	}

	for _, key := range route.PathKeys {
		value, err := u301PathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := u301PathValue(input, key)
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

	if req.ActionID != "u301.delete_link" {
		query.Set("workspaceId", workspaceID)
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
	headers := map[string]string{"accept": "application/json", "Authorization": "Bearer " + secret}

	var body any

	body = nil
	if req.ActionID == "u301.shorten_link" {
		payload := map[string]any{}
		for _, key := range route.Body {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		body = []any{payload}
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
		return nil, providers.ProviderRedactError(u301StatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "u301"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "u301"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func u301BuildBody(input map[string]any, route U301Route, secret string) (any, error) {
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

func u301RequireField(input map[string]any, name string) error {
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

func u301PathValue(input map[string]any, name string) (string, error) {
	if err := u301RequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func u301StatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
