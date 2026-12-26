package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lightspeedVTAPIBaseURL = "https://webservices.lightspeedvt.net/REST/V1"

type lightspeedVTExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLightspeedVTExecutor() *lightspeedVTExecutor {
	return &lightspeedVTExecutor{client: http.DefaultClient, baseURL: lightspeedVTAPIBaseURL}
}

func (e *lightspeedVTExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lightspeed_vt.list_users", "lightspeed_vt.get_user", "lightspeed_vt.list_courses",
		"lightspeed_vt.get_course", "lightspeed_vt.list_locations", "lightspeed_vt.get_location":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	key, err := providers.ParseAPIKeyCredential(req.Credentials, "LightSpeed VT")
	if err != nil {
		return nil, err
	}
	var credential struct {
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APISecret) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The LightSpeed VT Connection credential needs an apiSecret.")
	}
	secret := strings.TrimSpace(credential.APISecret)
	derived := base64.StdEncoding.EncodeToString([]byte(key + ":" + secret))
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(providers.ProviderRedactError(err, key), secret), derived)
	}

	path := ""
	var resultKey string
	query := url.Values{}
	switch req.ActionID {
	case "lightspeed_vt.list_users":
		path, resultKey = "/users", "users"
		lightspeedVTQuery(query, req.Input)
	case "lightspeed_vt.get_user":
		id, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path, resultKey = "/users/"+providers.JSEncode(id), "user"
	case "lightspeed_vt.list_courses":
		path, resultKey = "/courses", "courses"
		lightspeedVTQuery(query, req.Input)
	case "lightspeed_vt.get_course":
		id, err := providers.ProviderInputString(req.Input, "courseId")
		if err != nil {
			return nil, err
		}
		path, resultKey = "/courses/"+providers.JSEncode(id), "course"
	case "lightspeed_vt.list_locations":
		path, resultKey = "/locations", "locations"
		lightspeedVTQuery(query, req.Input)
	case "lightspeed_vt.get_location":
		id, err := providers.ProviderInputString(req.Input, "locationId")
		if err != nil {
			return nil, err
		}
		path, resultKey = "/locations/"+providers.JSEncode(id), "location"
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"authorization": "Basic " + derived},
	})
	if err != nil {
		return nil, redact(err)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LightSpeed VT response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lightspeedVTErrorMessage(payload, status), key)
		message = providers.ProviderRedactKey(message, secret)
		message = providers.ProviderRedactKey(message, derived)
		return nil, redact(providers.ProviderStatusError(status, message))
	}
	if resultKey == "users" || resultKey == "courses" || resultKey == "locations" {
		items, _ := payload.([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{resultKey: items}, nil
	}
	return map[string]any{resultKey: payload}, nil
}

func lightspeedVTErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}

func lightspeedVTQuery(query url.Values, input map[string]any) {
	for key, value := range input {
		if value == nil {
			continue
		}
		if list, ok := value.([]any); ok {
			parts := make([]string, 0, len(list))
			for _, item := range list {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			query.Set(key, strings.Join(parts, ","))
			continue
		}
		if text := providers.ProviderStringValue(value); text != "" {
			query.Set(key, text)
		}
	}
}
