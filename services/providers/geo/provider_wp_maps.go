package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const wpMapsAPIBaseURL = "https://svr.wpmaps.net/v1"

type wpMapsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWpMapsExecutor() *wpMapsExecutor {
	return &wpMapsExecutor{client: http.DefaultClient, baseURL: wpMapsAPIBaseURL}
}

func (e *wpMapsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "WP Maps", providers.APIKeyQuery("access_token"))
	if err != nil {
		return nil, err
	}
	var credential struct {
		ClientID string `json:"clientId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || credential.ClientID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The WP Maps Connection needs a clientId.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "wp_maps.create_products", "wp_maps.update_products":
		products, ok := input["products"]
		if !ok || products == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "products is required.")
		}
		method, path, body = http.MethodPost, "/products/save", map[string]any{"data": products}
	case "wp_maps.delete_products":
		ids, ok := input["productIds"]
		if !ok || ids == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "productIds is required.")
		}
		method, path, body = http.MethodPost, "/products/delete", map[string]any{"ids": ids}
	case "wp_maps.get_product":
		id, err := wpMapsPositiveInt(input, "productId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/products/get/"+strconv.Itoa(id)
	case "wp_maps.list_products":
		method, path = http.MethodGet, "/products/all"
	case "wp_maps.create_stores", "wp_maps.update_stores":
		stores, ok := input["stores"]
		if !ok || stores == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stores is required.")
		}
		payload := map[string]any{"data": stores}
		if geocoder := providers.ProviderOptionalString(input, "geocoder"); geocoder != "" {
			payload["geocoder"] = geocoder
		}
		method, path, body = http.MethodPost, "/stores/save", payload
	case "wp_maps.delete_stores":
		ids, ok := input["storeIds"]
		if !ok || ids == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "storeIds is required.")
		}
		method, path, body = http.MethodPost, "/stores/delete", map[string]any{"ids": ids}
	case "wp_maps.get_store":
		id, err := wpMapsPositiveInt(input, "storeId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/stores/get/"+strconv.Itoa(id)
	case "wp_maps.list_stores":
		method, path = http.MethodGet, "/stores/all"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query := url.Values{
		"access_token": {auth.QueryValue},
		"client_id":    {credential.ClientID},
	}
	if language := providers.ProviderOptionalString(input, "language"); language != "" {
		query.Set("lang", language)
	}
	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Body:    body,
		Headers: providers.ProviderRequestHeaders(providers.APIKeyAuth{}, nil),
	}, "WP Maps", secret)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, credential.ClientID)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WP Maps returned an invalid payload.")
	}
	return payload, nil
}

func wpMapsPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return value, nil
}
