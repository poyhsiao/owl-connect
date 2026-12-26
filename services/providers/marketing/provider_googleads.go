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

const googleadsAPIBaseURL = "https://googleads.googleapis.com/v25"

type GoogleadsRoute struct {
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

var googleadsRequiredFields = map[string][]string{
	"googleads.add_or_remove_to_customer_list": []string{"developerToken", "customerId", "resourceName", "emails"},
	"googleads.create_customer_list":           []string{"developerToken", "customerId", "name"},
	"googleads.get_campaign_by_id":             []string{"developerToken", "customerId", "campaignId"},
	"googleads.get_campaign_by_name":           []string{"developerToken", "customerId", "name"},
	"googleads.list_accessible_customers":      []string{"developerToken"},
	"googleads.list_customer_lists":            []string{"developerToken", "customerId"},
	"googleads.mutate_ad_groups":               []string{"developerToken", "customerId", "operations"},
	"googleads.mutate_campaigns":               []string{"developerToken", "customerId", "operations"},
	"googleads.search_stream_gaql":             []string{"developerToken", "customerId", "query"},
}

var googleadsRoutes = map[string]GoogleadsRoute{
	"googleads.add_or_remove_to_customer_list": {
		Method: "POST",
		Path:   "/customers/{customerId}/customerLists:mutate",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
		Body: []string{"resourceName", "emails", "operation"},
	},
	"googleads.create_customer_list": {
		Method: "POST",
		Path:   "/customers/{customerId}/customerLists:mutate",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
		Body: []string{"name", "description"},
	},
	"googleads.get_campaign_by_id": {
		Method: "GET",
		Path:   "/customers/{customerId}/campaigns",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
	},
	"googleads.get_campaign_by_name": {
		Method: "GET",
		Path:   "/customers/{customerId}/campaigns",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
	},
	"googleads.list_accessible_customers": {
		Method: "GET",
		Path:   "/customers:listAccessibleCustomers",
	},
	"googleads.list_customer_lists": {
		Method: "GET",
		Path:   "/customers/{customerId}/customerLists",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
	},
	"googleads.mutate_ad_groups": {
		Method: "POST",
		Path:   "/customers/{customerId}/adGroups:mutate",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
		Body: []string{"operations", "validateOnly", "partialFailure"},
	},
	"googleads.mutate_campaigns": {
		Method: "POST",
		Path:   "/customers/{customerId}/campaigns:mutate",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
		Body: []string{"operations", "validateOnly", "partialFailure", "responseContentType"},
	},
	"googleads.search_stream_gaql": {
		Method: "POST",
		Path:   "/customers/{customerId}/googleAds:searchStream",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
		Body: []string{"query", "summaryRowSetting"},
	},
}

type GoogleadsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogleadsExecutor() *GoogleadsExecutor {
	return &GoogleadsExecutor{client: http.DefaultClient, baseURL: googleadsAPIBaseURL}
}

func (e *GoogleadsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googleadsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Ads")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Ads", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googleadsRequiredFields[req.ActionID] {
		if err := googleadsRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googleadsRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := googleadsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googleadsPathValue(input, key)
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
	if devToken, _ := req.Input["developerToken"].(string); strings.TrimSpace(devToken) != "" {
		headers["developer-token"] = strings.TrimSpace(devToken)
	} else if devToken, _ := credential.Extra["developerToken"].(string); strings.TrimSpace(devToken) != "" {
		headers["developer-token"] = strings.TrimSpace(devToken)
	}

	body, err := googleadsBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Ads"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Ads"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Ads"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googleadsBuildBody(input map[string]any, route GoogleadsRoute) (any, error) {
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

func googleadsRequireField(input map[string]any, name string) error {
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

func googleadsPathValue(input map[string]any, name string) (string, error) {
	if err := googleadsRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
