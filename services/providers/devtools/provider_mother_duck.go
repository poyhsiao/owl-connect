package devtools

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const motherDuckAPIBaseURL = "https://api.motherduck.com"

var motherDuckActionNames = map[string]bool{
	"mother_duck.create_token":             true,
	"mother_duck.create_user":              true,
	"mother_duck.delete_token":             true,
	"mother_duck.delete_user":              true,
	"mother_duck.get_user_duckling_config": true,
	"mother_duck.list_active_accounts":     true,
	"mother_duck.list_tokens":              true,
	"mother_duck.set_user_duckling_config": true,
}

type motherDuckExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMotherDuckExecutor() *motherDuckExecutor {
	return &motherDuckExecutor{client: http.DefaultClient, baseURL: motherDuckAPIBaseURL}
}

func (e *motherDuckExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !motherDuckActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MotherDuck", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var body map[string]any
	var username string
	switch req.ActionID {
	case "mother_duck.list_active_accounts":
		path = "/v1/active_accounts"
	case "mother_duck.create_user":
		username, err = providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/v1/users", map[string]any{"username": username}
	case "mother_duck.delete_user":
		username, err = providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/users/"+providers.JSEncode(username)
	case "mother_duck.list_tokens":
		username, err = providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		path = "/v1/users/" + providers.JSEncode(username) + "/tokens"
	case "mother_duck.create_token":
		username, err = providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"name": name}
		for _, key := range []string{"ttl", "token_type"} {
			if value, exists := req.Input[key]; exists && value != nil {
				body[key] = value
			}
		}
		method, path = http.MethodPost, "/v1/users/"+providers.JSEncode(username)+"/tokens"
	case "mother_duck.delete_token":
		username, err = providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		tokenID, err := providers.ProviderInputString(req.Input, "token_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/users/"+providers.JSEncode(username)+"/tokens/"+providers.JSEncode(tokenID)
	case "mother_duck.get_user_duckling_config":
		username, err = providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		path = "/v1/users/" + providers.JSEncode(username) + "/instances"
	case "mother_duck.set_user_duckling_config":
		username, err = providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		config, ok := req.Input["config"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "config must be an object.")
		}
		method, path, body = http.MethodPut, "/v1/users/"+providers.JSEncode(username)+"/instances", map[string]any{"config": config}
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := motherDuckErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}

	switch req.ActionID {
	case "mother_duck.list_active_accounts":
		return map[string]any{"accounts": motherDuckArray(payload, "accounts")}, nil
	case "mother_duck.create_user", "mother_duck.delete_user":
		return map[string]any{"username": motherDuckResponseUsername(payload, username)}, nil
	case "mother_duck.list_tokens":
		tokens := make([]any, 0)
		for _, item := range motherDuckArray(payload, "tokens") {
			tokens = append(tokens, motherDuckNormalizeToken(item))
		}
		return map[string]any{"tokens": tokens}, nil
	case "mother_duck.create_token":
		return map[string]any{"token": motherDuckNormalizeToken(payload)}, nil
	case "mother_duck.delete_token":
		return map[string]any{"success": true}, nil
	case "mother_duck.get_user_duckling_config":
		return map[string]any{"config": payload}, nil
	case "mother_duck.set_user_duckling_config":
		return map[string]any{"config": payload}, nil
	}

	return payload, nil
}

func motherDuckErrorMessage(payload any, status int) string {
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "code"} {
			if message := providers.ProviderOptionalString(object, key); message != "" {
				return message
			}
		}
	}

	return "MotherDuck request failed with HTTP " + strconv.Itoa(status)
}

func motherDuckResponseUsername(payload any, fallback string) string {
	if object, ok := payload.(map[string]any); ok {
		if name := providers.ProviderOptionalString(object, "username"); name != "" {
			return name
		}
	}

	return fallback
}

func motherDuckArray(payload any, key string) []any {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	list, _ := object[key].([]any)
	if list == nil {
		return []any{}
	}

	return list
}

func motherDuckNormalizeToken(value any) map[string]any {
	token, _ := value.(map[string]any)
	if token == nil {
		token = map[string]any{}
	}
	out := map[string]any{"raw": token}
	for _, key := range []string{"id", "name", "token", "expire_at", "created_ts", "token_type"} {
		out[key] = providers.ProviderOptionalString(token, key)
	}
	if readOnly, ok := token["read_only"].(bool); ok {
		out["read_only"] = readOnly
	}

	return out
}
