package geo

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const postgridVerifyAPIBaseURL = "https://api.postgrid.com/v1/addver"

type postgridVerifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPostgridVerifyExecutor() *postgridVerifyExecutor {
	return &postgridVerifyExecutor{client: http.DefaultClient, baseURL: postgridVerifyAPIBaseURL}
}

func (e *postgridVerifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PostGrid Verify", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"x-api-key":  auth.HeaderValue,
		"accept":     "application/json",
		"user-agent": providers.ProviderUserAgent,
	}
	var path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "postgrid_verify.verify_address":
		path = "/verifications"
		query = url.Values{}
		for _, key := range []string{"includeDetails", "geocode", "properCase"} {
			if value, ok, err := providers.OptionalBool(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.FormatBool(value))
			}
		}
		body = providers.ProviderPickMap(req.Input, "address", "line1", "line2", "city", "provinceOrState", "postalOrZip", "country")
	case "postgrid_verify.autocomplete_address":
		path = "/completions"
		partial, err := providers.ProviderInputString(req.Input, "partialStreet")
		if err != nil {
			return nil, err
		}
		body = providers.ProviderPickMap(req.Input, "index", "pcFilter", "cityFilter", "stateFilter", "countryFilter")
		body["partialStreet"] = partial
	case "postgrid_verify.parse_address":
		path = "/parses"
		address, err := providers.ProviderInputString(req.Input, "address")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"address": address}
	case "postgrid_verify.lookup_city_state_from_postal":
		path = "/zip_codes"
		postal, err := providers.ProviderInputString(req.Input, "postalOrZip")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"postalOrZip": postal}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(body) > 0 {
		headers["Content-Type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: http.MethodPost, URL: target, Headers: headers, Body: body}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "PostGrid Verify", secret, false)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "PostGrid Verify returned an invalid payload")
	}
	return value, nil
}
