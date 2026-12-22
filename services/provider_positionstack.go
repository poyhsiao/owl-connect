package services

import (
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

func newPositionstackExecutor() *positionstackExecutor {
	return &positionstackExecutor{client: http.DefaultClient, baseURL: positionstackBaseURL}
}

func (e *positionstackExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Positionstack", apiKeyQuery("access_key"))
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
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query, err := providerInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set("query", query)
	for _, name := range []string{"country", "region", "language"} {
		if value := providerOptionalString(req.Input, name); value != "" {
			params.Set(name, value)
		}
	}
	if limit, ok, err := providerOptionalInt(req.Input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 80 {
			return nil, runtimeErr(ErrInvalidInput, "limit must be between 1 and 80.")
		}
		params.Set("limit", strconv.Itoa(limit))
	}
	if fields := stringListQuery(req.Input["fields"]); fields != "" {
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

	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if decodeErr != nil {
		return nil, decodeErr
	}
	if object, ok := payload.(map[string]any); ok {
		if errorObject, ok := object["error"].(map[string]any); ok {
			return nil, positionstackError(errorObject)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, http.StatusText(status))
	}

	return payload, nil
}

func positionstackError(object map[string]any) error {
	message := stringOrEmpty(object["message"])
	switch code := stringOrEmpty(object["code"]); code {
	case "usage_limit_reached", "rate_limit_reached":
		return providerStatusError(http.StatusTooManyRequests, message)
	case "invalid_access_key", "missing_access_key":
		return providerStatusError(http.StatusUnauthorized, message)
	case "validation_error":
		return providerStatusError(http.StatusBadRequest, message)
	default:
		return providerStatusError(http.StatusBadGateway, message)
	}
}
