package geo

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strconv"
)

const positionstackBaseURL = "https://api.positionstack.com/v1"

// positionstackExecutor implements the Positionstack geocoding actions.
type positionstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPositionstackExecutor() *positionstackExecutor {
	return &positionstackExecutor{client: http.DefaultClient, baseURL: positionstackBaseURL}
}

func (e *positionstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Positionstack", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	path := ""
	switch req.ActionID {
	case "positionstack.forward_geocode":
		path = "/forward"
	case "positionstack.reverse_geocode":
		path = "/reverse"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set("query", query)
	for _, name := range []string{"country", "region", "language"} {
		if value := providers.ProviderOptionalString(req.Input, name); value != "" {
			params.Set(name, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 80 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 80.")
		}
		params.Set("limit", strconv.Itoa(limit))
	}
	if fields := providers.ProviderStringListQuery(req.Input["fields"]); fields != "" {
		params.Set("fields", fields)
	}
	for _, name := range []string{"country_module", "sun_module", "timezone_module", "bbox_module"} {
		if value, ok := req.Input[name].(bool); ok {
			if value {
				params.Set(name, "1")
			} else {
				params.Set(name, "0")
			}
		}
	}
	params.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, decodeErr
	}
	if object, ok := payload.(map[string]any); ok {
		if errorObject, ok := object["error"].(map[string]any); ok {
			return nil, positionstackError(errorObject)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, http.StatusText(status))
	}

	return payload, nil
}

func positionstackError(object map[string]any) error {
	message := providers.ProviderStringOrEmpty(object["message"])
	switch code := providers.ProviderStringOrEmpty(object["code"]); code {
	case "usage_limit_reached", "rate_limit_reached":
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case "invalid_access_key", "missing_access_key":
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case "validation_error":
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}
