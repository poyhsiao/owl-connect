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

const waboxappAPIBaseURL = "https://www.waboxapp.com"

type waboxappExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWaboxappExecutor() *waboxappExecutor {
	return &waboxappExecutor{client: http.DefaultClient, baseURL: waboxappAPIBaseURL}
}

func (e *waboxappExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	token, uid, secret, err := waboxappCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	var form url.Values
	if req.ActionID == "waboxapp.get_account_status" {
		path = "/api/status/" + providers.JSEncode(uid)
		form = url.Values{"token": {token}}
	} else {
		fields, err := waboxappSendFields(req.ActionID, input)
		if err != nil {
			return nil, err
		}
		path = "/api/send/" + strings.TrimPrefix(req.ActionID, "waboxapp.send_")
		form = url.Values{"token": {token}, "uid": {uid}}
		for key, value := range fields {
			form.Set(key, value)
		}
	}
	method := http.MethodGet
	if req.ActionID != "waboxapp.get_account_status" {
		method = http.MethodPost
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if method == http.MethodGet {
		target += "?" + form.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded;charset=UTF-8"},
	}
	if method == http.MethodPost {
		call.Form = form
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Waboxapp response must be a JSON object."), secret)
	}
	if status >= 400 {
		message := providers.ProviderErrorMessage(object)
		if message == "" {
			message = fmt.Sprintf("Waboxapp request failed with status %d", status)
		}
		mapped := status
		if mapped >= 500 {
			mapped = http.StatusBadGateway
		}
		return nil, providers.ProviderRedactError(&contract.RuntimeError{
			Code: "provider_error", Status: mapped, Message: providers.ProviderRedactKey(message, secret),
		}, secret)
	}
	if object["success"] != true {
		message := providers.ProviderErrorMessage(object)
		if message == "" {
			message = "Waboxapp reported an unsuccessful response."
		}
		return nil, providers.ProviderRedactError(
			&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: providers.ProviderRedactKey(message, secret)},
			secret,
		)
	}
	if req.ActionID == "waboxapp.get_account_status" {
		uidValue, _ := object["uid"].(string)
		if uidValue == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Waboxapp status response is missing uid.")
		}
		battery, _ := providers.ProviderInteger(object["battery"])
		plugged, _ := object["plugged"].(string)
		var pluggedBool any
		if plugged == "1" {
			pluggedBool = true
		} else if plugged == "0" {
			pluggedBool = false
		}
		return map[string]any{"account": map[string]any{
			"uid":            uidValue,
			"hookUrl":        providers.ProviderNullableString(object["hook_url"]),
			"alias":          providers.ProviderNullableString(object["alias"]),
			"platform":       providers.ProviderNullableString(object["platform"]),
			"batteryPercent": providers.ProviderNullableNumber(battery),
			"plugged":        pluggedBool,
			"locale":         providers.ProviderNullableString(object["locale"]),
			"raw":            object,
		}}, nil
	}
	customUID, _ := object["custom_uid"].(string)
	if customUID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Waboxapp send response is missing custom_uid.")
	}
	return map[string]any{"success": true, "customUid": customUID, "raw": object}, nil
}

func waboxappCredential(credentials string) (token, uid, secret string, err error) {
	token, err = providers.ProviderAPIKey(credentials, "Waboxapp", true)
	if err != nil {
		return "", "", "", err
	}
	var credential struct {
		UID string `json:"uid"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Waboxapp Connection credential must be JSON with an apiKey.")
	}
	uid = strings.TrimSpace(credential.UID)
	if uid == "" {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "Waboxapp requires uid in the Connection credential.")
	}
	return strings.TrimSpace(token), uid, strings.TrimSpace(token), nil
}

func waboxappSendFields(action string, input map[string]any) (map[string]string, error) {
	var urlKey string
	switch action {
	case "waboxapp.send_chat", "waboxapp.send_image", "waboxapp.send_link", "waboxapp.send_media":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	fields := map[string]string{}
	for _, key := range []string{"to", "customUid"} {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		if key == "customUid" {
			fields["custom_uid"] = value
		} else {
			fields["to"] = value
		}
	}
	if action == "waboxapp.send_chat" {
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "text is required.")
		}
		fields["text"] = text
		return fields, nil
	}
	switch action {
	case "waboxapp.send_image":
		urlKey = "imageUrl"
	case "waboxapp.send_link":
		urlKey = "linkUrl"
	case "waboxapp.send_media":
		urlKey = "mediaUrl"
	}
	value, err := providers.ProviderInputString(input, urlKey)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", urlKey)
	}
	fields["url"] = value
	for inputKey, formKey := range map[string]string{
		"caption": "caption", "description": "description", "urlThumb": "url_thumb",
	} {
		if text := providers.ProviderOptionalString(input, inputKey); text != "" {
			fields[formKey] = text
		}
	}
	return fields, nil
}
