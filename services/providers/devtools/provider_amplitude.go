package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	amplitudeAPIBaseURL   = "https://amplitude.com"
	amplitudeEUAPIBaseURL = "https://analytics.eu.amplitude.com"
)

type amplitudeCredential struct {
	APIKey        string `json:"apiKey"`
	APIKeyID      string `json:"apiKeyId"`
	DataResidency string `json:"dataResidency"`
}

// amplitudeExecutor implements the Amplitude Dashboard REST actions.
type amplitudeExecutor struct {
	client *http.Client
	// baseURL overrides the residency-specific API host in tests.
	baseURL string
}

func NewAmplitudeExecutor() *amplitudeExecutor {
	return &amplitudeExecutor{client: http.DefaultClient}
}

func (e *amplitudeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "amplitude.list_events", "amplitude.get_event_segmentation", "amplitude.search_user", "amplitude.get_user_activity":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := readAmplitudeCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = amplitudeBaseURL(credential.DataResidency)
	}
	if value := providers.ProviderOptionalString(req.Input, "dataResidency"); value != "" {
		residency, err := amplitudeResidency(value)
		if err != nil {
			return nil, err
		}
		if e.baseURL == "" {
			baseURL = amplitudeBaseURL(residency)
		}
	}

	switch req.ActionID {
	case "amplitude.list_events":
		payload, err := e.request(ctx, credential, baseURL, "/api/2/events/list", nil)
		if err != nil {
			return nil, err
		}
		record, err := amplitudeRecord(payload, "Amplitude events list response")
		events, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Amplitude events list data must be an array.")
		}

		return map[string]any{"events": events, "raw": payload}, nil
	case "amplitude.get_event_segmentation":
		query, err := amplitudeSegmentationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, baseURL, "/api/2/events/segmentation", query)
		if err != nil {
			return nil, err
		}
		record, err := amplitudeRecord(payload, "Amplitude event segmentation response")
		if err != nil {
			return nil, err
		}
		result, _ := record["data"].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}

		return map[string]any{"result": result, "raw": payload}, nil
	case "amplitude.search_user":
		user, err := providers.ProviderInputString(req.Input, "user")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, baseURL, "/api/2/usersearch", url.Values{"user": {user}})
		if err != nil {
			return nil, err
		}
		record, err := amplitudeRecord(payload, "Amplitude user search response")
		if err != nil {
			return nil, err
		}
		matches, ok := record["matches"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Amplitude user search matches must be an array.")
		}
		out := map[string]any{"matches": matches, "raw": payload}
		if kind, ok := record["type"].(string); ok && kind != "" {
			out["type"] = kind
		}

		return out, nil
	default:
		user, err := providers.ProviderInputString(req.Input, "user")
		if err != nil {
			return nil, err
		}
		query := url.Values{"user": {user}}
		for _, name := range []string{"offset", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, name); err != nil {
				return nil, err
			} else if ok {
				query.Set(name, fmt.Sprint(value))
			}
		}
		if direction := providers.ProviderOptionalString(req.Input, "direction"); direction != "" {
			query.Set("direction", direction)
		}
		payload, err := e.request(ctx, credential, baseURL, "/api/2/useractivity", query)
		if err != nil {
			return nil, err
		}
		record, err := amplitudeRecord(payload, "Amplitude user activity response")
		if err != nil {
			return nil, err
		}
		userData, _ := record["userData"].(map[string]any)
		if userData == nil {
			userData = map[string]any{}
		}
		events, _ := record["events"].([]any)
		if events == nil {
			events = []any{}
		}

		return map[string]any{"userData": userData, "events": events, "raw": payload}, nil
	}
}

func (e *amplitudeExecutor) request(ctx context.Context, credential amplitudeCredential, baseURL, path string, query url.Values) (any, error) {
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	authorization := amplitudeAuthorization(credential.APIKeyID, credential.APIKey)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"authorization": authorization,
			"accept":        "application/json",
		},
	})
	if err != nil {
		return nil, amplitudeRedact(providers.ProviderRedactError(err, credential.APIKey), authorization)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Amplitude returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := amplitudeErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Amplitude request failed with %d", status)
		}
		message = providers.ProviderRedactKey(message, credential.APIKey)
		message = providers.ProviderRedactKey(message, authorization)

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func readAmplitudeCredential(credentials string) (amplitudeCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return amplitudeCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Amplitude Connection has no api_key credential.")
	}
	var credential amplitudeCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return amplitudeCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Amplitude Connection credential must be JSON with an apiKey and apiKeyId.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return amplitudeCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Amplitude Connection credential needs an apiKey.")
	}
	credential.APIKeyID = strings.TrimSpace(credential.APIKeyID)
	if credential.APIKeyID == "" {
		return amplitudeCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Amplitude Connection credential needs an apiKeyId.")
	}
	residency, err := amplitudeResidency(credential.DataResidency)
	if err != nil {
		return amplitudeCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "dataResidency must be default or eu")
	}
	credential.DataResidency = residency

	return credential, nil
}

func amplitudeResidency(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case "", "default":
		return "default", nil
	case "eu":
		return "eu", nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "dataResidency must be default or eu")
	}
}

func amplitudeBaseURL(residency string) string {
	if residency == "eu" {
		return amplitudeEUAPIBaseURL
	}

	return amplitudeAPIBaseURL
}

func amplitudeAuthorization(apiKeyID, secret string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKeyID+":"+secret))
}

func amplitudeRedact(err error, authorization string) error {
	return providers.ProviderRedactError(err, strings.TrimPrefix(authorization, "Basic "))
}

func amplitudeErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, key := range []string{"error", "message", "details"} {
		if message, ok := record[key].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func amplitudeRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func amplitudeSegmentationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if event, ok := input["event"]; ok && event != nil {
		encoded, err := json.Marshal(event)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "event must be JSON serializable.")
		}
		query.Set("e", string(encoded))
	}
	if second, ok := input["secondEvent"]; ok && second != nil {
		encoded, err := json.Marshal(second)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "secondEvent must be JSON serializable.")
		}
		query.Set("e2", string(encoded))
	}
	for _, name := range []string{"start", "end"} {
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return nil, err
		}
		query.Set(name, value)
	}
	if segments, ok := input["segments"]; ok && segments != nil {
		encoded, err := json.Marshal(segments)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "segments must be JSON serializable.")
		}
		query.Set("s", string(encoded))
	}
	for name, key := range map[string]string{
		"metric": "m", "userType": "n", "groupBy": "g", "secondGroupBy": "g2",
		"formula": "formula",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(key, value)
		}
	}
	for name, key := range map[string]string{
		"interval": "i", "limit": "limit", "rollingWindow": "rollingWindow", "rollingAverage": "rollingAverage",
	} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
			return nil, err
		} else if ok {
			query.Set(key, fmt.Sprint(value))
		}
	}

	return query, nil
}

// amplitudeProxy forwards caller requests to the residency-specific Amplitude
// host with the connection's Basic credentials, reusing the bounded generic proxy.
type amplitudeProxy struct{}

func NewAmplitudeProxy() *amplitudeProxy {
	return &amplitudeProxy{}
}

func (p *amplitudeProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readAmplitudeCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": amplitudeBaseURL(credential.DataResidency),
		"apiKey":  credential.APIKey,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Amplitude Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{
				"authorization": amplitudeAuthorization(credential.APIKeyID, apiKey),
				"accept":        "application/json",
				"user-agent":    providers.ProviderUserAgent,
			}
		},
	}

	return forward.Proxy(ctx, req)
}
