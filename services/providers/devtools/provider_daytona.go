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

const daytonaAPIBaseURL = "https://app.daytona.io/api"

type daytonaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDaytonaExecutor() *daytonaExecutor {
	return &daytonaExecutor{client: http.DefaultClient, baseURL: daytonaAPIBaseURL}
}

var daytonaActionNames = map[string]bool{
	"daytona.list_sandboxes": true,
	"daytona.get_sandbox":    true,
	"daytona.create_sandbox": true,
	"daytona.start_sandbox":  true,
	"daytona.stop_sandbox":   true,
	"daytona.delete_sandbox": true,
}

func (e *daytonaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !daytonaActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Daytona", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, "/sandbox"
	var query url.Values
	var body any
	switch req.ActionID {
	case "daytona.list_sandboxes":
		query = daytonaListQuery(req.Input)
	case "daytona.create_sandbox":
		method, body = http.MethodPost, req.Input
	default:
		id, err := providers.ProviderInputString(req.Input, "sandboxIdOrName")
		if err != nil {
			return nil, err
		}
		encoded := providers.JSEncode(id)
		switch req.ActionID {
		case "daytona.get_sandbox":
			path = "/sandbox/" + encoded
		case "daytona.start_sandbox":
			method, path = http.MethodPost, "/sandbox/"+encoded+"/start"
		case "daytona.stop_sandbox":
			method, path = http.MethodPost, "/sandbox/"+encoded+"/stop"
			if force, ok := req.Input["force"].(bool); ok {
				query = url.Values{"force": {strconv.FormatBool(force)}}
			}
		case "daytona.delete_sandbox":
			method, path = http.MethodDelete, "/sandbox/"+encoded
		}
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := daytonaErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if req.ActionID == "daytona.list_sandboxes" {
		record, _ := payload.(map[string]any)
		return map[string]any{"sandboxes": record["items"], "nextCursor": record["nextCursor"]}, nil
	}

	return map[string]any{"sandbox": payload}, nil
}

func daytonaListQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range input {
		switch typed := value.(type) {
		case string:
			query.Set(key, typed)
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		case []any:
			for _, item := range typed {
				if text, ok := item.(string); ok {
					query.Add(key, text)
				}
			}
		}
	}

	return query
}

func daytonaErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	if message, ok := record["error"].(string); ok {
		return message
	}

	return ""
}
