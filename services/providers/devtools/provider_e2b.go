package devtools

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

const e2bBaseURL = "https://api.e2b.app"

// E2bExecutor implements E2B sandbox lifecycle actions.
type E2bExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewE2bExecutor() *E2bExecutor { return &E2bExecutor{} }

func (e *E2bExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return e2bBaseURL
}

func (e *E2bExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *E2bExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "e2b.create_sandbox", "e2b.list_sandboxes", "e2b.get_sandbox", "e2b.delete_sandbox":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "E2B", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "e2b.create_sandbox":
		templateID, err := providers.ProviderInputString(req.Input, "templateID")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"templateID": templateID}
		if timeout, ok, err := providers.ProviderOptionalInt(req.Input, "timeout"); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "timeout must be an integer.")
		} else if ok {
			body["timeout"] = timeout
		}
		for _, name := range []string{"autoPause", "autoPauseMemory", "autoResume", "secure", "allow_internet_access", "network", "metadata", "envVars", "mcp", "volumeMounts"} {
			if value, exists := req.Input[name]; exists && value != nil {
				body[name] = value
			}
		}
		payload, err := e.request(ctx, auth, secret, "/sandboxes", http.MethodPost, nil, body, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "E2B create sandbox response must be an object")
		}

		return map[string]any{"sandbox": record}, nil
	case "e2b.list_sandboxes":
		query := url.Values{}
		if metadata := providers.ProviderOptionalString(req.Input, "metadata"); metadata != "" {
			query.Set("metadata", metadata)
		}
		if nextToken := providers.ProviderOptionalString(req.Input, "nextToken"); nextToken != "" {
			query.Set("nextToken", nextToken)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be an integer.")
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if value, exists := req.Input["state"]; exists && value != nil {
			items, ok := value.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "state must be an array of strings.")
			}
			states := make([]string, 0, len(items))
			for _, item := range items {
				text, ok := item.(string)
				if !ok || text == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "state must be an array of strings.")
				}
				states = append(states, text)
			}
			if len(states) > 0 {
				query.Set("state", strings.Join(states, ","))
			}
		}
		payload, err := e.request(ctx, auth, secret, "/v2/sandboxes", http.MethodGet, query, nil, nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "E2B returned a non-array sandboxes payload")
		}
		sandboxes := make([]any, 0, len(items))
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "E2B sandbox must be an object")
			}
			sandboxes = append(sandboxes, item)
		}

		return map[string]any{"sandboxes": sandboxes}, nil
	case "e2b.get_sandbox":
		id, err := providers.ProviderInputString(req.Input, "sandboxID")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/sandboxes/"+providers.JSEncode(id), http.MethodGet, nil, nil, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "E2B get sandbox response must be an object")
		}

		return map[string]any{"sandbox": record}, nil
	default:
		id, err := providers.ProviderInputString(req.Input, "sandboxID")
		if err != nil {
			return nil, err
		}
		_, err = e.request(ctx, auth, secret, "/sandboxes/"+providers.JSEncode(id), http.MethodDelete, nil, nil, map[string]any{"sandboxID": id, "success": true})
		if err != nil {
			return nil, err
		}

		return map[string]any{"sandboxID": id, "success": true}, nil
	}
}

func (e *E2bExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path, method string, query url.Values, body, emptySuccess any) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: endpoint, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := e2bErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("E2B request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if payload == nil {
		return emptySuccess, nil
	}

	return payload, nil
}

func e2bErrorMessage(payload any) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return ""
}
