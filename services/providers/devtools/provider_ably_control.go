package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ablyControlAPIBaseURL = "https://control.ably.net/v1"

// ablyControlExecutor implements the Ably Control API account, app, key and queue actions.
type ablyControlExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAblyControlExecutor() *ablyControlExecutor {
	return &ablyControlExecutor{client: http.DefaultClient, baseURL: ablyControlAPIBaseURL}
}

func (e *ablyControlExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Ably Control", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "ably_control.get_current_account":
		payload, err := e.call(ctx, auth, http.MethodGet, "/me", nil, nil, false)
		if err != nil {
			return nil, err
		}
		me, err := ablyControlMe(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"me": me}, nil
	case "ably_control.get_account_stats":
		accountID, err := ablyControlAccountID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodGet, "/accounts/"+providers.JSEncode(accountID)+"/stats", ablyControlStatsQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		stats, err := ablyControlArray(payload, "account stats response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"stats": stats}, nil
	case "ably_control.get_app_stats":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodGet, "/apps/"+providers.JSEncode(appID)+"/stats", ablyControlStatsQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		stats, err := ablyControlArray(payload, "app stats response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"stats": stats}, nil
	case "ably_control.list_apps":
		accountID, err := ablyControlAccountID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodGet, "/accounts/"+providers.JSEncode(accountID)+"/apps", nil, nil, false)
		if err != nil {
			return nil, err
		}
		items, err := ablyControlArray(payload, "apps response")
		if err != nil {
			return nil, err
		}
		apps := make([]any, 0, len(items))
		for _, item := range items {
			app, err := ablyControlApp(item)
			if err != nil {
				return nil, err
			}
			apps = append(apps, app)
		}
		return map[string]any{"apps": apps}, nil
	case "ably_control.create_app":
		accountID, err := ablyControlAccountID(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := ablyControlAppBody(req.Input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodPost, "/accounts/"+providers.JSEncode(accountID)+"/apps", nil, body, false)
		if err != nil {
			return nil, err
		}
		app, err := ablyControlApp(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"app": app}, nil
	case "ably_control.update_app":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		body, err := ablyControlAppBody(req.Input, false)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodPatch, "/apps/"+providers.JSEncode(appID), nil, body, false)
		if err != nil {
			return nil, err
		}
		app, err := ablyControlApp(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"app": app}, nil
	case "ably_control.delete_app":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		if _, err := e.call(ctx, auth, http.MethodDelete, "/apps/"+providers.JSEncode(appID), nil, nil, true); err != nil {
			return nil, err
		}
		return map[string]any{"success": true}, nil
	case "ably_control.list_keys":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodGet, "/apps/"+providers.JSEncode(appID)+"/keys", nil, nil, false)
		if err != nil {
			return nil, err
		}
		items, err := ablyControlArray(payload, "keys response")
		if err != nil {
			return nil, err
		}
		keys := make([]any, 0, len(items))
		for _, item := range items {
			key, err := ablyControlKey(item)
			if err != nil {
				return nil, err
			}
			keys = append(keys, key)
		}
		return map[string]any{"keys": keys}, nil
	case "ably_control.create_key":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		body, err := ablyControlKeyBody(req.Input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodPost, "/apps/"+providers.JSEncode(appID)+"/keys", nil, body, false)
		if err != nil {
			return nil, err
		}
		key, err := ablyControlKey(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"key": key}, nil
	case "ably_control.update_key":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		keyID, err := providers.ProviderInputString(req.Input, "keyId")
		if err != nil {
			return nil, err
		}
		body, err := ablyControlKeyBody(req.Input, false)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodPatch, "/apps/"+providers.JSEncode(appID)+"/keys/"+providers.JSEncode(keyID), nil, body, false)
		if err != nil {
			return nil, err
		}
		key, err := ablyControlKey(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"key": key}, nil
	case "ably_control.revoke_key":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		keyID, err := providers.ProviderInputString(req.Input, "keyId")
		if err != nil {
			return nil, err
		}
		if _, err := e.call(ctx, auth, http.MethodPost, "/apps/"+providers.JSEncode(appID)+"/keys/"+providers.JSEncode(keyID)+"/revoke", nil, nil, true); err != nil {
			return nil, err
		}
		return map[string]any{"success": true}, nil
	case "ably_control.list_queues":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, http.MethodGet, "/apps/"+providers.JSEncode(appID)+"/queues", nil, nil, false)
		if err != nil {
			return nil, err
		}
		items, err := ablyControlArray(payload, "queues response")
		if err != nil {
			return nil, err
		}
		queues := make([]any, 0, len(items))
		for _, item := range items {
			queue, err := ablyControlQueue(item)
			if err != nil {
				return nil, err
			}
			queues = append(queues, queue)
		}
		return map[string]any{"queues": queues}, nil
	case "ably_control.create_queue":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		region, err := providers.ProviderInputString(req.Input, "region")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"name": name, "region": region}
		for _, field := range []string{"ttl", "maxLength"} {
			value, ok, err := providers.ProviderOptionalInt(req.Input, field)
			if err != nil {
				return nil, err
			}
			if ok {
				body[field] = value
			}
		}
		payload, err := e.call(ctx, auth, http.MethodPost, "/apps/"+providers.JSEncode(appID)+"/queues", nil, body, false)
		if err != nil {
			return nil, err
		}
		queue, err := ablyControlQueue(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"queue": queue}, nil
	case "ably_control.delete_queue":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		queueID, err := providers.ProviderInputString(req.Input, "queueId")
		if err != nil {
			return nil, err
		}
		if _, err := e.call(ctx, auth, http.MethodDelete, "/apps/"+providers.JSEncode(appID)+"/queues/"+providers.JSEncode(queueID), nil, nil, true); err != nil {
			return nil, err
		}
		return map[string]any{"success": true}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *ablyControlExecutor) call(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any, allowEmpty bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload, parseErr := ablyControlPayload(raw)
	if parseErr != nil {
		return nil, parseErr
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(ablyControlErrorMessage(payload, status), auth.HeaderValue)
		return nil, ablyControlStatusError(status, message)
	}
	if payload == nil && !allowEmpty {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably Control returned an empty response.")
	}

	return payload, nil
}

func ablyControlPayload(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably Control returned invalid JSON.")
	}

	return payload, nil
}

func ablyControlErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if object, ok := record["error"].(map[string]any); ok {
			if message, ok := object["message"].(string); ok && message != "" {
				return message
			}
		}
	}

	return fmt.Sprintf("ably control request failed with status %d", status)
}

func ablyControlStatusError(status int, message string) error {
	mapped := status
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		mapped = http.StatusUnauthorized
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		mapped = http.StatusBadRequest
	case status == http.StatusTooManyRequests:
		mapped = http.StatusTooManyRequests
	case status == 0:
		mapped = http.StatusInternalServerError
	}

	return providers.ProviderStatusError(mapped, message)
}

func ablyControlAccountID(input map[string]any) (string, error) {
	if accountID := providers.ProviderOptionalString(input, "accountId"); accountID != "" {
		return accountID, nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "accountId is required.")
}

func ablyControlStatsQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, field := range []string{"start", "end", "limit"} {
		if value := ablyControlScalar(input[field]); value != "" {
			query.Set(field, value)
		}
	}
	for _, field := range []string{"unit", "direction"} {
		if value, ok := input[field].(string); ok && value != "" {
			query.Set(field, value)
		}
	}

	return query
}

func ablyControlScalar(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case string:
		return typed
	default:
		return ""
	}
}

func ablyControlAppBody(input map[string]any, requireName bool) (map[string]any, error) {
	body := map[string]any{}
	if requireName {
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		body["name"] = name
	} else if name, ok := input["name"].(string); ok {
		body["name"] = name
	}
	if status, ok := input["status"].(string); ok {
		body["status"] = status
	}
	if tlsOnly, ok := input["tlsOnly"].(bool); ok {
		body["tlsOnly"] = tlsOnly
	}
	for _, field := range []string{"fcmKey", "fcmServiceAccount", "fcmProjectId", "apnsCertificate", "apnsPrivateKey"} {
		if value, ok := input[field]; ok {
			switch typed := value.(type) {
			case nil:
				body[field] = nil
			case string:
				body[field] = typed
			}
		}
	}
	if sandbox, ok := input["apnsUseSandboxEndpoint"].(bool); ok {
		body["apnsUseSandboxEndpoint"] = sandbox
	}

	return body, nil
}

func ablyControlKeyBody(input map[string]any, requireNameAndCapability bool) (map[string]any, error) {
	body := map[string]any{}
	if requireNameAndCapability {
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		body["name"] = name
	} else if name, ok := input["name"].(string); ok {
		body["name"] = name
	}
	capability, hasCapability := input["capability"].(map[string]any)
	if requireNameAndCapability && !hasCapability {
		return nil, contract.Errorf(contract.ErrInvalidInput, "capability is required.")
	}
	if hasCapability {
		body["capability"] = capability
	}

	return body, nil
}

func ablyControlMe(payload any) (map[string]any, error) {
	me, err := ablyControlObject(payload, "me response")
	if err != nil {
		return nil, err
	}
	token, err := ablyControlObject(me["token"], "token response")
	if err != nil {
		return nil, err
	}
	user, err := ablyControlObject(me["user"], "user response")
	if err != nil {
		return nil, err
	}
	account, err := ablyControlObject(me["account"], "account response")
	if err != nil {
		return nil, err
	}
	accountID, err := ablyControlRequiredString(account["id"], "account.id")
	if err != nil {
		return nil, err
	}
	accountName, err := ablyControlRequiredString(account["name"], "account.name")
	if err != nil {
		return nil, err
	}

	tokenOut := ablyControlCopy(token)
	switch token["id"].(type) {
	case string, float64:
		tokenOut["id"] = token["id"]
	default:
		tokenOut["id"] = ""
	}
	if name, ok := token["name"].(string); ok {
		tokenOut["name"] = name
	} else {
		tokenOut["name"] = ""
	}
	capabilities := make([]any, 0)
	if list, ok := token["capabilities"].([]any); ok {
		for _, item := range list {
			if capability, ok := item.(string); ok {
				capabilities = append(capabilities, capability)
			}
		}
	}
	tokenOut["capabilities"] = capabilities

	userOut := ablyControlCopy(user)
	switch user["id"].(type) {
	case string, float64:
		userOut["id"] = user["id"]
	default:
		userOut["id"] = ""
	}
	if email, ok := user["email"].(string); ok {
		userOut["email"] = email
	} else {
		userOut["email"] = ""
	}

	return map[string]any{
		"token":   tokenOut,
		"user":    userOut,
		"account": map[string]any{"id": accountID, "name": accountName},
	}, nil
}

func ablyControlApp(payload any) (map[string]any, error) {
	raw, err := ablyControlObject(payload, "app response")
	if err != nil {
		return nil, err
	}
	id, err := ablyControlRequiredString(raw["id"], "app.id")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":                     id,
		"accountId":              ablyControlOptionalString(raw["accountId"]),
		"name":                   ablyControlOptionalString(raw["name"]),
		"status":                 ablyControlOptionalString(raw["status"]),
		"tlsOnly":                ablyControlOptionalBoolean(raw["tlsOnly"]),
		"apnsUseSandboxEndpoint": ablyControlOptionalBoolean(raw["apnsUseSandboxEndpoint"]),
		"raw":                    raw,
	}, nil
}

func ablyControlKey(payload any) (map[string]any, error) {
	raw, err := ablyControlObject(payload, "key response")
	if err != nil {
		return nil, err
	}
	id, err := ablyControlRequiredString(raw["id"], "key.id")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":         id,
		"appId":      ablyControlOptionalString(raw["appId"]),
		"name":       ablyControlOptionalString(raw["name"]),
		"status":     ablyControlOptionalInteger(raw["status"]),
		"key":        ablyControlOptionalString(raw["key"]),
		"capability": ablyControlOptionalRecord(raw["capability"]),
		"created":    ablyControlOptionalInteger(raw["created"]),
		"modified":   ablyControlOptionalInteger(raw["modified"]),
		"raw":        raw,
	}, nil
}

func ablyControlQueue(payload any) (map[string]any, error) {
	raw, err := ablyControlObject(payload, "queue response")
	if err != nil {
		return nil, err
	}
	id, err := ablyControlRequiredString(raw["id"], "queue.id")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":         id,
		"appId":      ablyControlOptionalString(raw["appId"]),
		"name":       ablyControlOptionalString(raw["name"]),
		"region":     ablyControlOptionalString(raw["region"]),
		"state":      ablyControlOptionalString(raw["state"]),
		"ttl":        ablyControlOptionalInteger(raw["ttl"]),
		"maxLength":  ablyControlOptionalInteger(raw["maxLength"]),
		"deadletter": ablyControlOptionalBoolean(raw["deadletter"]),
		"raw":        raw,
	}, nil
}

func ablyControlArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably Control returned an invalid %s.", label)
	}

	return items, nil
}

func ablyControlObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ably Control returned an invalid %s.", label)
	}

	return record, nil
}

func ablyControlRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Ably Control response is missing %s.", field)
	}

	return text, nil
}

func ablyControlOptionalString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func ablyControlOptionalInteger(value any) any {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return typed
	default:
		return nil
	}
}

func ablyControlOptionalBoolean(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func ablyControlOptionalRecord(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func ablyControlCopy(value map[string]any) map[string]any {
	copied := make(map[string]any, len(value))
	for key, item := range value {
		copied[key] = item
	}

	return copied
}
