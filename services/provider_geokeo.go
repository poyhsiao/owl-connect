package services

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const geokeoBaseURL = "https://geokeo.com"

type geokeoExecutor struct {
	client  *http.Client
	baseURL string
}

func newGeokeoExecutor() *geokeoExecutor {
	return &geokeoExecutor{client: http.DefaultClient, baseURL: geokeoBaseURL}
}

func (e *geokeoExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "geokeo.geocode_forward", "geokeo.geocode_reverse":
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Geokeo", apiKeyQuery("api"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	path := "/geocode/v1/search.php"
	switch req.ActionID {
	case "geokeo.geocode_forward":
		q, err := providerInputString(req.Input, "q")
		if err != nil {
			return nil, err
		}
		query.Set("q", q)
		if country := strings.TrimSpace(providerOptionalString(req.Input, "country")); country != "" {
			query.Set("country", country)
		}
	case "geokeo.geocode_reverse":
		lat, ok, err := providerOptionalNumber(req.Input, "lat")
		if err != nil || !ok {
			return nil, runtimeErr(ErrInvalidInput, "lat must be a number.")
		}
		lng, ok, err := providerOptionalNumber(req.Input, "lng")
		if err != nil || !ok {
			return nil, runtimeErr(ErrInvalidInput, "lng must be a number.")
		}
		path = "/geocode/v1/reverse.php"
		query.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
		query.Set("lng", strconv.FormatFloat(lng, 'f', -1, 64))
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}

	payload, err := providerJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		payload = map[string]any{}
	}

	if message, code := geokeoStatusError(payload); code != nil {
		return nil, runtimeErr(code, "%s", providerRedactKey(message, auth.QueryValue))
	}
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, "Geokeo request failed.")
	}

	return payload, nil
}

// geokeoStatusError maps the provider's status field onto a runtime error.
func geokeoStatusError(payload any) (string, *RuntimeError) {
	object, ok := payload.(map[string]any)
	if !ok {
		return "", nil
	}
	status, _ := object["status"].(string)
	if status == "" || status == "ok" || status == "ZERO_RESULTS" {
		return "", nil
	}
	switch status {
	case "OVER_QUERY_LIMIT":
		return status, &RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}
	case "INVALID_REQUEST", "ACCESS_DENIED":
		return status, ErrInvalidInput
	default:
		return status, &RuntimeError{Code: "provider_error", Status: http.StatusBadGateway}
	}
}
