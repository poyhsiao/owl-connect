package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bigDataCloudAPIBaseURL = "https://api-bdc.net"

// bigDataCloudExecutor implements the IP geolocation, network intelligence,
// timezone and reverse geocoding actions.
type bigDataCloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBigDataCloudExecutor() *bigDataCloudExecutor {
	return &bigDataCloudExecutor{client: http.DefaultClient, baseURL: bigDataCloudAPIBaseURL}
}

func (e *bigDataCloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "big_data_cloud.get_country_by_ip", "big_data_cloud.get_network_by_ip",
		"big_data_cloud.get_timezone_by_ip", "big_data_cloud.reverse_geocode_with_timezone":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BigDataCloud", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "big_data_cloud.get_country_by_ip":
		return e.request(ctx, "/data/country-by-ip", bigDataCloudIPQuery(req.Input), auth, secret)
	case "big_data_cloud.get_network_by_ip":
		return e.request(ctx, "/data/network-by-ip", bigDataCloudIPQuery(req.Input), auth, secret)
	case "big_data_cloud.get_timezone_by_ip":
		query := bigDataCloudIPQuery(req.Input)
		utcReference, hasUTCReference, err := providers.ProviderOptionalInt(req.Input, "utcReference")
		if err != nil {
			return nil, err
		}
		if hasUTCReference {
			if utcReference < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "utcReference must be a non-negative integer.")
			}
			query.Set("utcReference", strconv.Itoa(utcReference))
		}

		return e.request(ctx, "/data/timezone-by-ip", query, auth, secret)
	case "big_data_cloud.reverse_geocode_with_timezone":
		latitude, hasLatitude, err := providers.ProviderOptionalNumber(req.Input, "latitude")
		if err != nil || !hasLatitude {
			return nil, contract.Errorf(contract.ErrInvalidInput, "latitude must be a number.")
		}
		if latitude < -90 || latitude > 90 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "latitude must be between -90 and 90.")
		}
		longitude, hasLongitude, err := providers.ProviderOptionalNumber(req.Input, "longitude")
		if err != nil || !hasLongitude {
			return nil, contract.Errorf(contract.ErrInvalidInput, "longitude must be a number.")
		}
		if longitude < -180 || longitude > 180 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "longitude must be between -180 and 180.")
		}
		query := url.Values{}
		query.Set("latitude", strconv.FormatFloat(latitude, 'f', -1, 64))
		query.Set("longitude", strconv.FormatFloat(longitude, 'f', -1, 64))
		bigDataCloudSetString(query, "localityLanguage", providers.ProviderOptionalString(req.Input, "localityLanguage"))

		return e.request(ctx, "/data/reverse-geocode-with-timezone", query, auth, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func bigDataCloudIPQuery(input map[string]any) url.Values {
	query := url.Values{}
	bigDataCloudSetString(query, "ip", providers.ProviderOptionalString(input, "ip"))
	bigDataCloudSetString(query, "localityLanguage", providers.ProviderOptionalString(input, "localityLanguage"))

	return query
}

func bigDataCloudSetString(query url.Values, name, value string) {
	if value != "" {
		query.Set(name, value)
	}
}

func (e *bigDataCloudExecutor) request(
	ctx context.Context,
	path string,
	query url.Values,
	auth providers.APIKeyAuth,
	secret string,
) (any, error) {
	query.Set(auth.QueryName, auth.QueryValue)
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := bigDataCloudPayload(raw)
	if status < 200 || status >= 300 {
		return nil, bigDataCloudStatusError(status, providers.ProviderRedactKey(bigDataCloudErrorMessage(payload, status), secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BigDataCloud response body is invalid.")
	}

	return record, nil
}

// bigDataCloudPayload mirrors the reference: an empty body is null, valid JSON
// keeps its type, and anything else stays plain text for the error message.
func bigDataCloudPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text
	}

	return payload
}

func bigDataCloudErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if nested, ok := record["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && text != "" {
				return text
			}
		}
		for _, field := range []string{"message", "error", "description", "detail"} {
			if text, ok := record[field].(string); ok && text != "" {
				return text
			}
		}
	}

	return "BigDataCloud request failed with HTTP " + strconv.Itoa(status)
}

func bigDataCloudStatusError(status int, message string) error {
	switch status {
	case http.StatusForbidden:
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusForbidden, Message: message}
	case http.StatusBadRequest, http.StatusNotFound, http.StatusMethodNotAllowed:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

// bigDataCloudProxy forwards caller requests to the API with the Connection's
// key as the key query parameter.
type bigDataCloudProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBigDataCloudProxy() *bigDataCloudProxy {
	return &bigDataCloudProxy{
		baseURL: bigDataCloudAPIBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *bigDataCloudProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BigDataCloud")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("key", apiKey)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BigDataCloud Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
