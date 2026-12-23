package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const cloroAPIBaseURL = "https://api.cloro.dev"

// cloroEndpoint is one Cloro API route from the reference action table.
type cloroEndpoint struct {
	path       string
	method     string
	timeout    time.Duration
	arrayField string
}

var cloroEndpoints = map[string]cloroEndpoint{
	"cloro.monitor_chatgpt":        {path: "/v1/monitor/chatgpt", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.monitor_gemini":         {path: "/v1/monitor/gemini", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.monitor_google":         {path: "/v1/monitor/google", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.monitor_google_news":    {path: "/v1/monitor/google/news", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.monitor_copilot":        {path: "/v1/monitor/copilot", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.monitor_perplexity":     {path: "/v1/monitor/perplexity", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.monitor_aimode":         {path: "/v1/monitor/aimode", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.monitor_google_product": {path: "/v1/monitor/google/product", method: http.MethodPost, timeout: 310 * time.Second},
	"cloro.resolve_google_link":    {path: "/v1/monitor/google/goto", method: http.MethodPost},
	"cloro.create_task":            {path: "/v1/async/task", method: http.MethodPost},
	"cloro.create_batch_tasks":     {path: "/v1/async/task/batch", method: http.MethodPost},
	"cloro.get_task":               {path: "/v1/async/task/{taskId}", method: http.MethodGet},
	"cloro.get_queue_status":       {path: "/v1/async/status", method: http.MethodGet},
	"cloro.clear_queue":            {path: "/v1/async/queue", method: http.MethodDelete},
	"cloro.get_credits":            {path: "/v1/credits", method: http.MethodGet},
	"cloro.list_countries":         {path: "/v1/countries", method: http.MethodGet, arrayField: "countries"},
	"cloro.list_states":            {path: "/v1/states", method: http.MethodGet, arrayField: "states"},
}

// cloroExecutor implements the Cloro monitoring, task and account reads.
type cloroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCloroExecutor() *cloroExecutor {
	return &cloroExecutor{client: http.DefaultClient, baseURL: cloroAPIBaseURL}
}

func (e *cloroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	endpoint, ok := cloroEndpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cloro", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := endpoint.path
	if strings.Contains(path, "{taskId}") {
		taskID, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{taskId}", providers.JSEncode(taskID))
	}
	target := strings.TrimRight(e.baseURL, "/") + path

	var body any
	if endpoint.method == http.MethodGet {
		query := url.Values{}
		for key, value := range req.Input {
			if key == "taskId" || value == nil {
				continue
			}
			if text := providers.ProviderStringValue(value); text != "" {
				query.Set(key, text)
			}
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	} else if endpoint.method == http.MethodPost {
		if req.ActionID == "cloro.create_batch_tasks" {
			body = req.Input["tasks"]
		} else {
			body = req.Input
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  endpoint.method,
		URL:     target,
		Body:    body,
		Timeout: endpoint.timeout,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if parseErr := json.Unmarshal(raw, &payload); parseErr != nil {
			payload = nil
		}
	}
	if status < 200 || status >= 300 {
		code, detail := cloroError(payload)
		message := fmt.Sprintf("Cloro request failed (%d)", status)
		if detail != "" {
			message += ": " + detail
		}
		message = providers.ProviderRedactKey(message, secret)
		if code == "INVALID_OR_EXPIRED_API_KEY" || code == "INVALID_API_KEY_FORMAT" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if endpoint.arrayField != "" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cloro response must be an array.")
		}
		return map[string]any{endpoint.arrayField: items}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cloro response must be an object.")
	}

	return record, nil
}

func cloroError(payload any) (string, string) {
	record, _ := payload.(map[string]any)
	errorRecord, _ := record["error"].(map[string]any)
	code, _ := errorRecord["code"].(string)
	message, _ := errorRecord["message"].(string)
	parts := make([]string, 0, 2)
	for _, part := range []string{code, message} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, strings.TrimSpace(part))
		}
	}

	return code, strings.Join(parts, ": ")
}

// cloroProxy forwards caller requests to the Cloro API with the stored key.
type cloroProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewCloroProxy() *cloroProxy {
	return &cloroProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", "Bearer " + apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
		baseURL: cloroAPIBaseURL,
	}
}

func (p *cloroProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cloro", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cloro Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
