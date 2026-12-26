package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gupshupAPIBaseURL = "https://api.gupshup.io"

type gupshupCredential struct {
	AppID string `json:"appId"`
}

type gupshupExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGupshupExecutor() *gupshupExecutor {
	return &gupshupExecutor{client: http.DefaultClient, baseURL: gupshupAPIBaseURL}
}

func (e *gupshupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Gupshup", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	var credential gupshupCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.AppID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gupshup Connection credential needs an appId.")
	}

	method, path := http.MethodGet, ""
	values := url.Values{}
	switch req.ActionID {
	case "gupshup.send_text_message":
		source, err := providers.ProviderInputString(req.Input, "source")
		if err != nil {
			return nil, err
		}
		destination, err := providers.ProviderInputString(req.Input, "destination")
		if err != nil {
			return nil, err
		}
		appName, err := providers.ProviderInputString(req.Input, "appName")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		message, err := json.Marshal(map[string]any{"type": "text", "text": text})
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "text is not serializable.")
		}
		method, path = http.MethodPost, "/wa/api/v1/msg"
		gupshupSet(values, "channel", "whatsapp")
		gupshupSet(values, "source", source)
		gupshupSet(values, "destination", destination)
		gupshupSet(values, "src.name", appName)
		gupshupSet(values, "message", string(message))
		if flag, ok := req.Input["disablePreview"].(bool); ok {
			gupshupSet(values, "disablePreview", fmt.Sprint(flag))
		}
	case "gupshup.send_template_message":
		source, err := providers.ProviderInputString(req.Input, "source")
		if err != nil {
			return nil, err
		}
		destination, err := providers.ProviderInputString(req.Input, "destination")
		if err != nil {
			return nil, err
		}
		appName, err := providers.ProviderInputString(req.Input, "appName")
		if err != nil {
			return nil, err
		}
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		params := []string{}
		if raw, ok := req.Input["parameters"]; ok && raw != nil {
			list, ok := raw.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "parameters must be a string array.")
			}
			for _, item := range list {
				text, ok := item.(string)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "parameters must be a string array.")
				}
				params = append(params, text)
			}
		}
		template, err := json.Marshal(map[string]any{"id": templateID, "params": params})
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "template is not serializable.")
		}
		method, path = http.MethodPost, "/wa/api/v1/template/msg"
		gupshupSet(values, "channel", "whatsapp")
		gupshupSet(values, "source", source)
		gupshupSet(values, "destination", destination)
		gupshupSet(values, "src.name", appName)
		gupshupSet(values, "template", string(template))
	case "gupshup.list_templates":
		path = "/wa/app/" + providers.JSEncode(credential.AppID) + "/template"
		for inputKey, param := range map[string]string{
			"pageNo": "pageNo", "pageSize": "pageSize", "templateStatus": "templateStatus",
			"templateCategory": "templateCategory", "templateType": "templateType",
			"quality": "quality", "languageCode": "languageCode",
		} {
			gupshupSet(values, param, req.Input[inputKey])
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			"apikey": secret,
			"accept": "application/json",
		},
	}
	if method == http.MethodGet {
		call.URL += "?" + values.Encode()
	} else {
		call.Form = values
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(gupshupErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func gupshupSet(values url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if strings.TrimSpace(typed) != "" {
			values.Set(key, typed)
		}
	case int:
		values.Set(key, fmt.Sprint(typed))
	case float64:
		values.Set(key, fmt.Sprint(int64(typed)))
	case bool:
		values.Set(key, fmt.Sprint(typed))
	}
}

func gupshupErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	if nested, ok := record["message"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := record["message"].(string); ok && text != "" {
		return text
	}

	return fmt.Sprintf("Gupshup request failed with status %d", status)
}
