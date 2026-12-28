package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const webflowAPIBaseURL = "https://api.webflow.com/v2"

type WebflowRoute struct {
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

var webflowRequiredFields = map[string][]string{
	"webflow.create_collection_item":   []string{"collectionId", "fieldData"},
	"webflow.delete_collection_item":   []string{"collectionId", "itemId"},
	"webflow.get_collection":           []string{"collectionId"},
	"webflow.get_collection_item":      []string{"collectionId", "itemId"},
	"webflow.get_site":                 []string{"siteId"},
	"webflow.list_collection_items":    []string{"collectionId"},
	"webflow.list_collections":         []string{"siteId"},
	"webflow.list_sites":               nil,
	"webflow.publish_collection_items": []string{"collectionId", "itemIds"},
	"webflow.publish_site":             []string{"siteId"},
	"webflow.update_collection_item":   []string{"collectionId", "itemId", "fieldData"},
}

var webflowRoutes = map[string]WebflowRoute{
	"webflow.create_collection_item": {
		Method: "POST",
		Path:   "/collections/{collectionId}/items",
		PathMap: map[string]string{
			"{collectionId}": "collectionId",
		},
		Body:          []string{"fieldData", "isArchived"},
		ExtraRequired: []string{"collectionId", "fieldData"},
	},
	"webflow.delete_collection_item": {
		Method: "DELETE",
		Path:   "/collections/{collectionId}/items/{itemId}",
		PathMap: map[string]string{
			"{collectionId}": "collectionId",
			"{itemId}":       "itemId",
		},
		ExtraRequired: []string{"collectionId", "itemId"},
	},
	"webflow.get_collection": {
		Method: "GET",
		Path:   "/collections/{collectionId}",
		PathMap: map[string]string{
			"{collectionId}": "collectionId",
		},
		ExtraRequired: []string{"collectionId"},
	},
	"webflow.get_collection_item": {
		Method: "GET",
		Path:   "/collections/{collectionId}/items/{itemId}",
		PathMap: map[string]string{
			"{collectionId}": "collectionId",
			"{itemId}":       "itemId",
		},
		Query:         []string{"cmsLocaleId"},
		ExtraRequired: []string{"collectionId", "itemId"},
	},
	"webflow.get_site": {
		Method: "GET",
		Path:   "/sites/{siteId}",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
		ExtraRequired: []string{"siteId"},
	},
	"webflow.list_collection_items": {
		Method: "GET",
		Path:   "/collections/{collectionId}/items",
		PathMap: map[string]string{
			"{collectionId}": "collectionId",
		},
		Query:         []string{"limit", "offset"},
		ExtraRequired: []string{"collectionId"},
	},
	"webflow.list_collections": {
		Method: "GET",
		Path:   "/sites/{siteId}/collections",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
		ExtraRequired: []string{"siteId"},
	},
	"webflow.list_sites": {
		Method: "GET",
		Path:   "/sites",
	},
	"webflow.publish_collection_items": {
		Method: "POST",
		Path:   "/collections/{collectionId}/items/publish",
		PathMap: map[string]string{
			"{collectionId}": "collectionId",
		},
		Body:          []string{"itemIds"},
		ExtraRequired: []string{"collectionId", "itemIds"},
	},
	"webflow.publish_site": {
		Method: "POST",
		Path:   "/sites/{siteId}/publish",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
		Body:          []string{"customDomains", "publishToWebflowSubdomain"},
		ExtraRequired: []string{"siteId"},
	},
	"webflow.update_collection_item": {
		Method: "PATCH",
		Path:   "/collections/{collectionId}/items/{itemId}",
		PathMap: map[string]string{
			"{collectionId}": "collectionId",
			"{itemId}":       "itemId",
		},
		Body:          []string{"fieldData", "isArchived"},
		ExtraRequired: []string{"collectionId", "itemId", "fieldData"},
	},
}

type WebflowExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewWebflowExecutor() *WebflowExecutor {
	return &WebflowExecutor{client: http.DefaultClient, baseURL: webflowAPIBaseURL, tokenURL: "https://api.webflow.com/oauth/access_token"}
}

func (e *WebflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := webflowRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Webflow")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.webflow.com/oauth/access_token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Webflow", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range webflowRequiredFields[req.ActionID] {
		if err := webflowRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := webflowRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := webflowPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := webflowPathValue(input, key)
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

	body, err := webflowBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Webflow"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Webflow"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Webflow"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func webflowBuildBody(input map[string]any, route WebflowRoute) (any, error) {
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

func webflowRequireField(input map[string]any, name string) error {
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

func webflowPathValue(input map[string]any, name string) (string, error) {
	if err := webflowRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
