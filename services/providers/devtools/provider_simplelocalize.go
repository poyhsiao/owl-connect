package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const simplelocalizeAPIBaseURL = "https://api.simplelocalize.io"

type simplelocalizeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSimplelocalizeExecutor() *simplelocalizeExecutor {
	return &simplelocalizeExecutor{client: http.DefaultClient, baseURL: simplelocalizeAPIBaseURL}
}

func (e *simplelocalizeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "SimpleLocalize")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{
		"accept":                 "application/json",
		"x-simplelocalize-token": secret,
		"content-type":           "application/json",
		"user-agent":             providers.ProviderUserAgent,
	}

	var method, path string
	var body map[string]any
	var query url.Values
	var transform func(map[string]any) (any, error)

	switch req.ActionID {
	case "simplelocalize.get_project":
		method, path = http.MethodGet, "/api/v2/project"
		transform = func(payload map[string]any) (any, error) {
			data, _ := payload["data"].(map[string]any)
			return map[string]any{"data": data}, nil
		}
	case "simplelocalize.list_translations":
		method, path = http.MethodGet, "/api/v2/translations"
		transform = simplelocalizeListTransform("translations")
	case "simplelocalize.update_translation":
		method, path, body = http.MethodPatch, "/api/v2/translations", providers.ProviderPickMap(input, "key", "language", "text", "namespace", "customerId", "reviewStatus")
		transform = simplelocalizeSuccess
	case "simplelocalize.list_translation_keys":
		method, path = http.MethodGet, "/api/v1/translation-keys"
		transform = simplelocalizeListTransform("translationKeys")
	case "simplelocalize.create_translation_key":
		method, path, body = http.MethodPost, "/api/v1/translation-keys", providers.ProviderPickMap(input, "key", "namespace", "description", "codeDescription", "charactersLimit", "lock", "deprecated", "tags", "attributes")
		transform = simplelocalizeSuccess
	case "simplelocalize.list_languages":
		method, path = http.MethodGet, "/api/v1/languages"
		transform = func(payload map[string]any) (any, error) {
			data := payload["data"]
			if data == nil {
				data = []any{}
			}
			return map[string]any{"languages": data}, nil
		}
	case "simplelocalize.create_language":
		method, path, body = http.MethodPost, "/api/v1/languages", providers.ProviderPickMap(input, "key", "name")
		transform = func(payload map[string]any) (any, error) {
			return map[string]any{"language": payload["data"]}, nil
		}
	case "simplelocalize.update_language":
		languageKey, err := providers.ProviderInputString(input, "languageKey")
		if err != nil {
			return nil, err
		}
		body = providers.ProviderPickMap(input, "key", "name")
		if body["key"] == nil && body["name"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "key or name is required.")
		}
		method, path = http.MethodPatch, "/api/v1/languages/"+providers.JSEncode(languageKey)
		transform = simplelocalizeSuccess
	case "simplelocalize.delete_language":
		method, path = http.MethodDelete, "/api/v1/languages/"+providers.JSEncode(providers.ProviderOptionalString(input, "languageKey"))
		transform = simplelocalizeSuccess
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if method == http.MethodGet {
		query = url.Values{}
		for key, value := range input {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "SimpleLocalize")
	}
	payload, err := providers.ProviderJSONObject(raw, "SimpleLocalize")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	out, err := transform(payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func simplelocalizeSuccess(map[string]any) (any, error) {
	return map[string]any{"success": true}, nil
}

func simplelocalizeListTransform(key string) func(map[string]any) (any, error) {
	return func(payload map[string]any) (any, error) {
		data := payload["data"]
		if data == nil {
			data = []any{}
		}
		pageDetails := payload["pageDetails"]
		return map[string]any{key: data, "pageDetails": pageDetails}, nil
	}
}
