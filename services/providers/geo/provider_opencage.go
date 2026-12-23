package geo

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const opencageBaseURL = "https://api.opencagedata.com"

// opencageExecutor implements the OpenCage geocoding actions.
type opencageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpencageExecutor() *opencageExecutor {
	return &opencageExecutor{client: http.DefaultClient, baseURL: opencageBaseURL}
}

func (e *opencageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "OpenCage", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	format := "json"
	params := url.Values{}
	switch req.ActionID {
	case "opencage.geocode_forward", "opencage.geocode_reverse", "opencage.geocode_geojson":
		q, err := providers.ProviderInputString(req.Input, "q")
		if err != nil {
			return nil, err
		}
		params.Set("q", q)
		if req.ActionID == "opencage.geocode_geojson" {
			format = "geojson"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	for _, name := range []string{"bounds", "language", "proximity", "countrycode"} {
		if value := providers.ProviderOptionalString(req.Input, name); value != "" {
			params.Set(name, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		params.Set("limit", strconv.Itoa(limit))
	}
	if confidence, ok, err := providers.ProviderOptionalInt(req.Input, "min_confidence"); err != nil {
		return nil, err
	} else if ok {
		if confidence < 1 || confidence > 10 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "min_confidence must be between 1 and 10.")
		}
		params.Set("min_confidence", strconv.Itoa(confidence))
	}
	for _, name := range []string{"abbrv", "add_request", "no_annotations", "pretty", "roadinfo", "normalizecity"} {
		if value, ok := req.Input[name].(bool); ok {
			if value {
				params.Set(name, "1")
			} else {
				params.Set(name, "0")
			}
		}
	}

	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/geocode/v1/" + format + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, opencageResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}

	return payload, nil
}

func opencageResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		if statusObject, ok := object["status"].(map[string]any); ok {
			message = providers.ProviderStringOrEmpty(statusObject["message"])
		}
		if message == "" {
			message = providers.ProviderStringOrEmpty(object["message"])
		}
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' {
		message = strings.TrimSpace(string(raw))
	}

	return providers.ProviderStatusError(status, message)
}
