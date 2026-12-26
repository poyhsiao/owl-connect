package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const renderBaseURL = "https://api.render.com/v1"

type renderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRenderExecutor() *renderExecutor {
	return &renderExecutor{client: http.DefaultClient, baseURL: renderBaseURL}
}

func (e *renderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Render", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{"Authorization": auth.HeaderValue}

	switch req.ActionID {
	case "render.get_current_user":
		return renderCall(ctx, e, secret, headers, http.MethodGet, "/users", nil, nil)

	case "render.list_workspaces":
		query := url.Values{}
		if err := renderAppendStringArrayQuery(query, "name", input["name"], false); err != nil {
			return nil, err
		}
		if err := renderAppendStringArrayQuery(query, "email", input["email"], false); err != nil {
			return nil, err
		}
		providers.SetQueryString(query, "cursor", providers.ProviderOptionalString(input, "cursor"))
		if err := renderAppendIntQuery(query, "limit", input["limit"]); err != nil {
			return nil, err
		}
		payload, err := renderCall(ctx, e, secret, headers, http.MethodGet, "/owners", query, nil)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		items, nextCursor, err := renderCursorCollection(payload, "owner")
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspaces": items, "nextCursor": nextCursor}, nil

	case "render.list_services":
		query := url.Values{}
		for _, key := range []string{"name", "type", "ownerId", "suspended"} {
			if err := renderAppendStringArrayQuery(query, key, input[key], false); err != nil {
				return nil, err
			}
		}
		if value, ok, err := providers.OptionalBool(input, "includePreviews"); err != nil {
			return nil, err
		} else if ok {
			query.Set("includePreviews", strconv.FormatBool(value))
		}
		providers.SetQueryString(query, "cursor", providers.ProviderOptionalString(input, "cursor"))
		if err := renderAppendIntQuery(query, "limit", input["limit"]); err != nil {
			return nil, err
		}
		payload, err := renderCall(ctx, e, secret, headers, http.MethodGet, "/services", query, nil)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		items, nextCursor, err := renderCursorCollection(payload, "service")
		if err != nil {
			return nil, err
		}
		return map[string]any{"services": items, "nextCursor": nextCursor}, nil

	case "render.get_service":
		id, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		return renderCall(ctx, e, secret, headers, http.MethodGet, "/services/"+providers.JSEncode(id), nil, nil)

	case "render.list_deploys":
		id, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := renderAppendStringArrayQuery(query, "status", input["status"], true); err != nil {
			return nil, err
		}
		providers.SetQueryString(query, "cursor", providers.ProviderOptionalString(input, "cursor"))
		if err := renderAppendIntQuery(query, "limit", input["limit"]); err != nil {
			return nil, err
		}
		payload, err := renderCall(ctx, e, secret, headers, http.MethodGet, "/services/"+providers.JSEncode(id)+"/deploys", query, nil)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		items, nextCursor, err := renderCursorCollection(payload, "deploy")
		if err != nil {
			return nil, err
		}
		return map[string]any{"deploys": items, "nextCursor": nextCursor}, nil

	case "render.trigger_deploy":
		id, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		_, hasDeployMode := input["deployMode"]
		if hasDeployMode {
			for _, key := range []string{"commitId", "imageUrl", "clearCache"} {
				if input[key] != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "deployMode cannot be combined with commitId, imageUrl, or clearCache.")
				}
			}
		}
		body := map[string]any{}
		if value, ok, err := providers.OptionalBool(input, "clearCache"); err != nil {
			return nil, err
		} else if ok && value {
			body["clearCache"] = "clear"
		} else {
			body["clearCache"] = "do_not_clear"
		}
		for field, key := range map[string]string{"commitId": "commitId", "imageUrl": "imageUrl", "deployMode": "deployMode"} {
			if text := providers.ProviderOptionalString(input, field); text != "" {
				body[key] = text
			}
		}
		target := e.baseURL + "/services/" + providers.JSEncode(id) + "/deploys"
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost, URL: target, Headers: headers, Body: body,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, renderStatusError(status, raw, secret)
		}
		if status == http.StatusAccepted {
			return map[string]any{"queued": true, "serviceId": id}, nil
		}
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Render returned invalid JSON.")
		}

		return record, nil

	case "render.rollback_deploy":
		serviceID, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		deployID, err := providers.ProviderInputString(input, "deployId")
		if err != nil {
			return nil, err
		}
		return renderCall(ctx, e, secret, headers, http.MethodPost, "/services/"+providers.JSEncode(serviceID)+"/rollback", nil,
			map[string]any{"deployId": deployID})

	case "render.restart_service", "render.suspend_service", "render.resume_service":
		id, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		action := strings.TrimSuffix(strings.TrimPrefix(req.ActionID, "render."), "_service")
		path := "/services/" + providers.JSEncode(id) + "/" + action
		_, _, err = renderRawCall(ctx, e, secret, headers, http.MethodPost, path, nil, nil)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{"ok": true, "serviceId": id, "action": action}, nil

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func renderRawCall(ctx context.Context, e *renderExecutor, secret string, headers map[string]string, method, path string, query url.Values, body any) ([]byte, int, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, secret)
	}

	return raw, status, nil
}

func renderCall(ctx context.Context, e *renderExecutor, secret string, headers map[string]string, method, path string, query url.Values, body any) (any, error) {
	raw, status, err := renderRawCall(ctx, e, secret, headers, method, path, query, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, renderStatusError(status, raw, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if value == nil {
		return map[string]any{}, nil
	}

	return value, nil
}

func renderStatusError(status int, raw []byte, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "Render request failed with HTTP " + strconv.Itoa(status)
	}
	var err error
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		err = contract.Errorf(contract.ErrInvalidInput, "%s", message)
	} else if status == http.StatusTooManyRequests {
		err = providers.ProviderStatusError(http.StatusTooManyRequests, message)
	} else if status >= 500 || status == http.StatusUnauthorized || status == http.StatusForbidden {
		err = providers.ProviderStatusError(http.StatusBadGateway, message)
	} else {
		err = providers.ProviderStatusError(status, message)
	}

	return providers.ProviderRedactError(err, secret)
}

func renderAppendStringArrayQuery(query url.Values, key string, value any, commaSeparated bool) error {
	if value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a string array.", key)
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || text == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be a string array.", key)
		}
		values = append(values, text)
	}
	if len(values) > 0 {
		if commaSeparated {
			query.Set(key, strings.Join(values, ","))
		} else {
			for _, text := range values {
				query.Add(key, text)
			}
		}
	}

	return nil
}

func renderAppendIntQuery(query url.Values, key string, value any) error {
	if value == nil {
		return nil
	}
	integer, ok := providers.ProviderInteger(value)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
	}
	query.Set(key, strconv.Itoa(integer))

	return nil
}

func renderCursorCollection(payload any, key string) ([]any, any, error) {
	entries, ok := payload.([]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Render list response must be an array.")
	}
	items := make([]any, 0, len(entries))
	var nextCursor any
	for _, entry := range entries {
		record, ok := entry.(map[string]any)
		if !ok {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Render list entry must be an object.")
		}
		value, ok := record[key].(map[string]any)
		if !ok {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Render response missing %s.", key)
		}
		items = append(items, value)
		if cursor, ok := record["cursor"].(string); ok && cursor != "" {
			nextCursor = cursor
		}
	}

	return items, nextCursor, nil
}
