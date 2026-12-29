package devtools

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

const keyzyBaseURL = "https://api.keyzy.io/v2"

type keyzyCredential struct {
	APIKey string         `json:"apiKey"`
	AppID  string         `json:"appId"`
	Values map[string]any `json:"values"`
}

type keyzyRoute struct {
	method string
	path   string
}

var keyzyRoutes = map[string]keyzyRoute{
	"keyzy.register_license":    {method: http.MethodPost, path: "/licenses/register"},
	"keyzy.get_license":         {method: http.MethodGet, path: "/licenses/show-license"},
	"keyzy.update_license_sku":  {method: http.MethodPost, path: "/licenses/update-sku"},
	"keyzy.update_license_time": {method: http.MethodPost, path: "/licenses/update-time"},
	"keyzy.delete_license":      {method: http.MethodDelete, path: "/licenses/destroy-serial"},
}

// keyzyExecutor implements the KEYZY license registration and management actions.
type keyzyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKeyzyExecutor() *keyzyExecutor {
	return &keyzyExecutor{client: http.DefaultClient, baseURL: keyzyBaseURL}
}

func (e *keyzyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := keyzyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := keyzyParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if err := keyzyValidateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + route.path
	var body any
	if req.ActionID == "keyzy.get_license" {
		serial, _ := req.Input["serial"].(string)
		target += "/" + providers.JSEncode(serial)
		query := url.Values{}
		query.Set("app_id", credential.AppID)
		query.Set("api_key", credential.APIKey)
		target += "?" + query.Encode()
	} else {
		body = make(map[string]any, len(req.Input)+2)
		for key, value := range req.Input {
			if value != nil {
				body.(map[string]any)[key] = value
			}
		}
		body.(map[string]any)["app_id"] = credential.AppID
		body.(map[string]any)["api_key"] = credential.APIKey
	}

	headers := map[string]string{"Accept": "application/json", "Content-Type": "application/json"}
	if body == nil {
		delete(headers, "Content-Type")
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KEYZY response was not a JSON object.")
	}
	message := keyzyErrorMessage(object["error"])
	if status < 200 || status >= 300 || message != "" {
		if message == "" {
			message = "KEYZY request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, credential.APIKey))
	}

	return object, nil
}

func keyzyParseCredential(credentials string) (keyzyCredential, error) {
	var credential keyzyCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The KEYZY Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.APIKey) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The KEYZY Connection credential needs an apiKey.")
	}
	if credential.AppID == "" {
		credential.AppID, _ = credential.Values["appId"].(string)
	}
	if strings.TrimSpace(credential.AppID) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The KEYZY Connection needs an appId.")
	}

	return credential, nil
}

func keyzyValidateInput(action string, input map[string]any) error {
	needsSerial := action == "keyzy.get_license" || action == "keyzy.update_license_sku" ||
		action == "keyzy.update_license_time" || action == "keyzy.delete_license"
	if needsSerial {
		serial, err := providers.ProviderInputString(input, "serial")
		if err != nil {
			return err
		}
		if serial == "." || serial == ".." {
			return contract.Errorf(contract.ErrInvalidInput, "serial must not be a dot path segment.")
		}
	}
	if action == "keyzy.register_license" {
		for _, field := range []string{"sku_number", "name", "email"} {
			if _, err := providers.ProviderInputString(input, field); err != nil {
				return err
			}
		}
		if licenseType := providers.ProviderOptionalString(input, "type"); licenseType != "" &&
			licenseType != "perpetual" && licenseType != "subscription" && licenseType != "trial" {
			return contract.Errorf(contract.ErrInvalidInput, "type must be perpetual, subscription or trial.")
		}
	}
	if action == "keyzy.delete_license" {
		licenseType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return err
		}
		if licenseType != "perpetual" && licenseType != "subscription" && licenseType != "trial" {
			return contract.Errorf(contract.ErrInvalidInput, "type must be perpetual, subscription or trial.")
		}
	}
	if action == "keyzy.update_license_sku" {
		for _, field := range []string{"current_sku_number", "new_sku_number"} {
			if _, err := providers.ProviderInputString(input, field); err != nil {
				return err
			}
		}
	}
	if action == "keyzy.update_license_time" {
		if _, ok, err := providers.ProviderOptionalInt(input, "end_at"); err != nil {
			return err
		} else if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "end_at must be an integer.")
		}
	}

	return nil
}

func keyzyErrorMessage(value any) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	switch message := object["message"].(type) {
	case string:
		if strings.TrimSpace(message) != "" {
			return message
		}
	case map[string]any:
		raw, err := json.Marshal(message)
		if err == nil {
			return string(raw)
		}
	}
	if text, ok := object["message"].(string); ok && text != "" {
		return text
	}

	return ""
}
