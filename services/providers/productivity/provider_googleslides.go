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

const googleslidesAPIBaseURL = "https://slides.googleapis.com/v1"

type GoogleslidesRoute struct {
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

var googleslidesRequiredFields = map[string][]string{
	"googleslides.create_presentation":               nil,
	"googleslides.get_page_thumbnail2":               []string{"presentationId", "pageObjectId"},
	"googleslides.presentations_batch_update":        []string{"presentationId", "requests"},
	"googleslides.presentations_copy_from_template":  []string{"templatePresentationId"},
	"googleslides.presentations_get":                 nil,
	"googleslides.presentations_pages_get":           []string{"presentationId", "pageObjectId"},
	"googleslides.presentations_pages_get_thumbnail": []string{"presentationId", "pageObjectId"},
}

var googleslidesRoutes = map[string]GoogleslidesRoute{
	"googleslides.create_presentation": {
		Method: "POST",
		Path:   "/presentations",
		Body:   []string{"title", "locale", "pageSize", "presentationId"},
	},
	"googleslides.get_page_thumbnail2": {
		Method: "GET",
		Path:   "/presentations/{presentationId}/pages/{pageObjectId}/thumbnail",
		PathMap: map[string]string{
			"{pageObjectId}":   "pageObjectId",
			"{presentationId}": "presentationId",
		},
	},
	"googleslides.presentations_batch_update": {
		Method: "POST",
		Path:   "/presentations/{presentationId}:batchUpdate",
		PathMap: map[string]string{
			"{presentationId}": "presentationId",
		},
		Body: []string{"requests", "writeControl"},
	},
	"googleslides.presentations_copy_from_template": {
		Method: "POST",
		Path:   "/presentations:batchCreate",
		Body:   []string{"templatePresentationId", "newTitle", "parentFolderId"},
	},
	"googleslides.presentations_get": {
		Method: "GET",
		Path:   "/presentations/{presentationId}",
		PathMap: map[string]string{
			"{presentationId}": "presentationId",
		},
	},
	"googleslides.presentations_pages_get": {
		Method: "GET",
		Path:   "/presentations/{presentationId}/pages/{pageObjectId}",
		PathMap: map[string]string{
			"{pageObjectId}":   "pageObjectId",
			"{presentationId}": "presentationId",
		},
	},
	"googleslides.presentations_pages_get_thumbnail": {
		Method: "GET",
		Path:   "/presentations/{presentationId}/pages/{pageObjectId}/thumbnail",
		PathMap: map[string]string{
			"{pageObjectId}":   "pageObjectId",
			"{presentationId}": "presentationId",
		},
	},
}

type GoogleslidesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogleslidesExecutor() *GoogleslidesExecutor {
	return &GoogleslidesExecutor{client: http.DefaultClient, baseURL: googleslidesAPIBaseURL}
}

func (e *GoogleslidesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googleslidesRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Slides")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Slides", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googleslidesRequiredFields[req.ActionID] {
		if err := googleslidesRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googleslidesRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := googleslidesPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googleslidesPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := googleslidesBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Slides"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Slides"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Slides"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googleslidesBuildBody(input map[string]any, route GoogleslidesRoute) (any, error) {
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

func googleslidesRequireField(input map[string]any, name string) error {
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

func googleslidesPathValue(input map[string]any, name string) (string, error) {
	if err := googleslidesRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
