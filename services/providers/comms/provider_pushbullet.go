package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pushbulletAPIBaseURL = "https://api.pushbullet.com/v2"

type pushbulletExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPushbulletExecutor() *pushbulletExecutor {
	return &pushbulletExecutor{client: http.DefaultClient, baseURL: pushbulletAPIBaseURL}
}

var pushbulletActionNames = map[string]bool{
	"pushbullet.get_current_user":    true,
	"pushbullet.list_devices":        true,
	"pushbullet.create_device":       true,
	"pushbullet.update_device":       true,
	"pushbullet.delete_device":       true,
	"pushbullet.list_pushes":         true,
	"pushbullet.create_push":         true,
	"pushbullet.update_push":         true,
	"pushbullet.delete_push":         true,
	"pushbullet.delete_all_pushes":   true,
	"pushbullet.list_chats":          true,
	"pushbullet.create_chat":         true,
	"pushbullet.update_chat":         true,
	"pushbullet.delete_chat":         true,
}

func (e *pushbulletExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !pushbulletActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Pushbullet", providers.APIKeyHeader("Access-Token", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	emptySuccess := false
	switch req.ActionID {
	case "pushbullet.get_current_user":
		path = "/users/me"
	case "pushbullet.list_devices":
		path = "/devices"
	case "pushbullet.create_device":
		method, path = http.MethodPost, "/devices"
		body = pushbulletCompact(req.Input)
	case "pushbullet.update_device":
		iden, err := pushbulletIDEN(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/devices/"+providers.JSEncode(iden)
		body = pushbulletWithoutIDEN(req.Input)
	case "pushbullet.delete_device":
		iden, err := pushbulletIDEN(req.Input)
		if err != nil {
			return nil, err
		}
		method, path, emptySuccess = http.MethodDelete, "/devices/"+providers.JSEncode(iden), true
	case "pushbullet.list_pushes":
		path = "/pushes"
		if active, ok, err := providers.ProviderOptionalBool(req.Input, "active"); err != nil {
			return nil, err
		} else if ok {
			query.Set("active", strconv.FormatBool(active))
		}
		if modified, ok, err := providers.ProviderOptionalNumber(req.Input, "modified_after"); err != nil {
			return nil, err
		} else if ok {
			query.Set("modified_after", fmt.Sprintf("%g", modified))
		}
		if cursor := providers.ProviderOptionalString(req.Input, "cursor"); cursor != "" {
			query.Set("cursor", cursor)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
	case "pushbullet.create_push":
		method, path = http.MethodPost, "/pushes"
		body = pushbulletCompact(req.Input)
	case "pushbullet.update_push":
		iden, err := pushbulletIDEN(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/pushes/"+providers.JSEncode(iden)
		body = pushbulletWithoutIDEN(req.Input)
	case "pushbullet.delete_push":
		iden, err := pushbulletIDEN(req.Input)
		if err != nil {
			return nil, err
		}
		method, path, emptySuccess = http.MethodDelete, "/pushes/"+providers.JSEncode(iden), true
	case "pushbullet.delete_all_pushes":
		method, path, emptySuccess = http.MethodDelete, "/pushes", true
	case "pushbullet.list_chats":
		path = "/chats"
	case "pushbullet.create_chat":
		method, path = http.MethodPost, "/chats"
		body = pushbulletCompact(map[string]any{"email": req.Input["email"]})
	case "pushbullet.update_chat":
		iden, err := pushbulletIDEN(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/chats/"+providers.JSEncode(iden)
		body = pushbulletCompact(map[string]any{"muted": req.Input["muted"]})
	case "pushbullet.delete_chat":
		iden, err := pushbulletIDEN(req.Input)
		if err != nil {
			return nil, err
		}
		method, path, emptySuccess = http.MethodDelete, "/chats/"+providers.JSEncode(iden), true
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Access-Token": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	message := pushbulletErrorMessage(payload)
	if status < 200 || status >= 300 {
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if payload == nil || (emptySuccess && isEmptyJSONObject(payload)) {
		return map[string]any{"deleted": true}, nil
	}
	return payload, nil
}

func pushbulletIDEN(input map[string]any) (string, error) {
	return providers.ProviderInputString(input, "iden")
}

func pushbulletCompact(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		if value != nil && value != "" {
			out[key] = value
		}
	}
	return out
}

func pushbulletWithoutIDEN(input map[string]any) map[string]any {
	values := make(map[string]any, len(input))
	for key, value := range input {
		if key != "iden" {
			values[key] = value
		}
	}
	return pushbulletCompact(values)
}

func pushbulletErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	errorRecord, ok := record["error"].(map[string]any)
	if !ok {
		return ""
	}
	message, _ := errorRecord["message"].(string)
	if param, ok := errorRecord["param"].(string); ok && param != "" {
		message += " (" + param + ")"
	}
	return strings.TrimSpace(message)
}

func isEmptyJSONObject(payload any) bool {
	record, ok := payload.(map[string]any)
	return ok && len(record) == 0
}
