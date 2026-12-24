package marketing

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

const airmeetDefaultBaseURL = "https://api-gateway.airmeet.com/prod"

var airmeetBaseURLs = map[string]string{
	"default": airmeetDefaultBaseURL,
	"eu":      "https://api-gateway-prod.eu.airmeet.com/prod",
	"us":      "https://api-gateway-prod.us.airmeet.com/prod",
}

// AirmeetExecutor implements the Airmeet event listing actions. Airmeet
// exchanges the access/secret key pair for a short-lived access token.
type AirmeetExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAirmeetExecutor() *AirmeetExecutor {
	return &AirmeetExecutor{}
}

func (e *AirmeetExecutor) baseURL(region string) string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return airmeetBaseURLs[region]
}

func (e *AirmeetExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *AirmeetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secretKey, accessKey, region, err := airmeetCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL(region)

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "airmeet.list_airmeets":
		path = "/airmeets"
		for _, field := range []string{"before", "after"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
		size, ok, err := providers.ProviderOptionalInt(req.Input, "size")
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set("size", strconv.Itoa(size))
		}
	case "airmeet.list_sessions", "airmeet.list_booths", "airmeet.list_tracks", "airmeet.list_custom_registration_fields":
		airmeetID, err := providers.ProviderInputString(req.Input, "airmeetId")
		if err != nil {
			return nil, err
		}
		suffixes := map[string]string{
			"airmeet.list_sessions":                   "/info",
			"airmeet.list_booths":                     "/booths",
			"airmeet.list_tracks":                     "/tracks",
			"airmeet.list_custom_registration_fields": "/custom-fields",
		}
		path = "/airmeet/" + url.PathEscape(airmeetID) + suffixes[req.ActionID]
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	token, _, err := airmeetAuthenticate(ctx, e.client(), baseURL, accessKey, secretKey)
	if err != nil {
		return nil, err
	}

	target := baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"content-type":           "application/json",
			"x-airmeet-access-token": token,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secretKey)
	}

	payload, err := airmeetPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, airmeetStatusError(status, payload, secretKey)
	}

	return airmeetNormalize(req.ActionID, payload)
}

func airmeetCredentials(credentials string) (secretKey, accessKey, region string, err error) {
	secretKey, err = providers.ParseAPIKeyCredential(credentials, "Airmeet")
	if err != nil {
		return "", "", "", err
	}
	var credential struct {
		AccessKey string `json:"accessKey"`
		Region    string `json:"region"`
	}
	_ = json.Unmarshal([]byte(credentials), &credential)
	accessKey = strings.TrimSpace(credential.AccessKey)
	if accessKey == "" {
		return "", "", "", contract.Errorf(contract.ErrInvalidInput, "accessKey must be a non-empty string.")
	}
	region = strings.ToLower(strings.TrimSpace(credential.Region))
	if region == "" {
		region = "default"
	}
	if _, ok := airmeetBaseURLs[region]; !ok {
		return "", "", "", contract.Errorf(contract.ErrInvalidInput, "region must be default, eu, or us.")
	}

	return secretKey, accessKey, region, nil
}

func airmeetAuthenticate(ctx context.Context, client *http.Client, baseURL, accessKey, secretKey string) (token, label string, err error) {
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    baseURL + "/auth",
		Headers: map[string]string{
			"content-type":         "application/json",
			"x-airmeet-access-key": accessKey,
			"x-airmeet-secret-key": secretKey,
		},
	})
	if err != nil {
		return "", "", providers.ProviderRedactError(err, secretKey)
	}
	payload, err := airmeetPayload(raw)
	if err != nil {
		return "", "", err
	}
	if status < 200 || status >= 300 {
		return "", "", airmeetStatusError(status, payload, secretKey)
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return "", "", contract.Errorf(contract.ErrProviderRequest, "Airmeet authentication data must be an object.")
	}
	token, ok = data["token"].(string)
	if !ok || strings.TrimSpace(token) == "" {
		return "", "", contract.Errorf(contract.ErrProviderRequest, "Airmeet authentication token is missing.")
	}

	return token, providers.ProviderStringValue(data["label"]), nil
}

func airmeetPayload(raw []byte) (map[string]any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Airmeet returned invalid JSON.")
	}
	payload, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Airmeet response must be an object.")
	}

	return payload, nil
}

func airmeetStatusError(status int, payload map[string]any, secret string) error {
	message := ""
	for _, field := range []string{"message", "statusMessage"} {
		if text, ok := payload[field].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
			break
		}
	}
	if message == "" {
		if nested, ok := payload["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
			}
		}
	}
	if message == "" {
		message = "Airmeet request failed with HTTP " + strconv.Itoa(status)
	}
	if status < 400 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}

func airmeetNormalize(actionID string, payload map[string]any) (map[string]any, error) {
	if actionID == "airmeet.list_airmeets" {
		data, err := airmeetRequiredArray(payload["data"], "data")
		if err != nil {
			return nil, err
		}
		cursors, _ := payload["cursors"].(map[string]any)
		if cursors == nil {
			cursors = map[string]any{}
		}

		return map[string]any{"data": data, "cursors": cursors}, nil
	}
	keys := map[string]string{
		"airmeet.list_sessions":                   "sessions",
		"airmeet.list_booths":                     "booths",
		"airmeet.list_tracks":                     "tracks",
		"airmeet.list_custom_registration_fields": "customFields",
	}
	key := keys[actionID]
	items, err := airmeetRequiredArray(payload[key], key)
	if err != nil {
		return nil, err
	}

	return map[string]any{key: items}, nil
}

func airmeetRequiredArray(value any, name string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Airmeet %s must be an array.", name)
	}

	return items, nil
}
