package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const polarAPIBaseURL = "https://api.polar.sh/v1"

type polarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPolarExecutor() *polarExecutor {
	return &polarExecutor{client: http.DefaultClient, baseURL: polarAPIBaseURL}
}

type polarRoute struct {
	path     string
	idField  string
	wrap     bool
}

var polarRoutes = map[string]polarRoute{
	"polar.list_organizations":                 {"/organizations/", "", false},
	"polar.get_organization":                   {"/organizations", "id", true},
	"polar.list_products":                      {"/products/", "", false},
	"polar.get_product":                        {"/products", "id", true},
	"polar.list_customers":                     {"/customers/", "", false},
	"polar.get_customer":                       {"/customers", "id", true},
	"polar.get_customer_by_external_id":        {"/customers/external", "external_id", true},
	"polar.get_customer_state":                 {"/customers", "id:state", true},
	"polar.get_customer_state_by_external_id":  {"/customers/external", "external_id:state", true},
	"polar.list_orders":                        {"/orders/", "", false},
	"polar.get_order":                          {"/orders", "id", true},
	"polar.list_subscriptions":                 {"/subscriptions/", "", false},
	"polar.get_subscription":                   {"/subscriptions", "id", true},
}

func (e *polarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Polar", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	route, ok := polarRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	path := route.path
	query := url.Values{}
	if route.idField == "" {
		for key, value := range req.Input {
			if key == "metadata" {
				if meta, ok := value.(map[string]any); ok {
					for name, entry := range meta {
						polarAppendQuery(query, "metadata["+name+"]", entry)
					}
				}
				continue
			}
			polarAppendQuery(query, key, value)
		}
	} else {
		name := strings.TrimSuffix(route.idField, ":state")
		id, err := providers.ProviderInputString(req.Input, name)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
		if strings.HasSuffix(route.idField, ":state") {
			path += "/state"
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json", "user-agent": providers.ProviderUserAgent},
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Polar", secret, false)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if !route.wrap {
		return value, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "polar response must be an object")
	}
	return map[string]any{"payload": record}, nil
}

func polarAppendQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			polarAppendQuery(query, key, item)
		}
	case map[string]any:
		return
	case bool:
		query.Add(key, strconv.FormatBool(typed))
	case float64:
		query.Add(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Add(key, strconv.Itoa(typed))
	default:
		if text := providers.ProviderStringValue(value); text != "" {
			query.Add(key, text)
		}
	}
}
