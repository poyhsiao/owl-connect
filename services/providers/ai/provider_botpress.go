package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const botpressAPIBaseURL = "https://api.botpress.cloud/v1/admin"

type botpressCredential struct {
	APIKey      string `json:"apiKey"`
	WorkspaceID string `json:"workspaceId"`
}

// botpressExecutor implements the Botpress workspace and bot actions.
type botpressExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBotpressExecutor() *botpressExecutor {
	return &botpressExecutor{client: http.DefaultClient, baseURL: botpressAPIBaseURL}
}

func (e *botpressExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readBotpressCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "botpress.list_workspaces":
		query := url.Values{}
		botpressSetString(query, "nextToken", req.Input["nextToken"])
		botpressSetString(query, "handle", req.Input["handle"])
		return e.request(ctx, credential, http.MethodGet, "/workspaces", query)
	case "botpress.list_bots":
		query := url.Values{}
		if dev, ok := req.Input["dev"].(bool); ok {
			query.Set("dev", strconv.FormatBool(dev))
		}
		botpressSetString(query, "nextToken", req.Input["nextToken"])
		botpressSetString(query, "sortField", req.Input["sortField"])
		botpressSetString(query, "sortDirection", req.Input["sortDirection"])
		if tags, ok := req.Input["tags"].(map[string]any); ok {
			for key, value := range tags {
				if text, ok := value.(string); ok {
					query.Set("tags["+key+"]", text)
				}
			}
		}
		return e.request(ctx, credential, http.MethodGet, "/bots", query)
	case "botpress.get_bot":
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodGet, "/bots/"+providers.JSEncode(botID), nil)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func readBotpressCredential(credentials string) (botpressCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return botpressCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Botpress Connection has no api_key credential.")
	}
	var credential botpressCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return botpressCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Botpress Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.WorkspaceID = strings.TrimSpace(credential.WorkspaceID)
	if credential.APIKey == "" {
		return botpressCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Botpress Connection credential needs an apiKey.")
	}
	if credential.WorkspaceID == "" {
		return botpressCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "botpress workspaceId is required")
	}

	return credential, nil
}

func (e *botpressExecutor) request(ctx context.Context, credential botpressCredential, method, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			"authorization":  "Bearer " + credential.APIKey,
			"x-workspace-id": credential.WorkspaceID,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status >= 200 && status < 300 {
			return nil, providers.ProviderRedactError(parseErr, credential.APIKey)
		}
		payload = map[string]any{"message": string(raw)}
	}
	if status < 200 || status >= 300 {
		message := botpressErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "Botpress request failed"
		}
		message = providers.ProviderRedactKey(message, credential.APIKey)
		if status >= 400 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden && status != http.StatusTooManyRequests {
			status = http.StatusBadRequest
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func botpressErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if text, ok := first["message"].(string); ok && text != "" {
				return text
			}
		}
		if text, ok := errors[0].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func botpressSetString(query url.Values, name string, value any) {
	if text, ok := value.(string); ok && text != "" {
		query.Set(name, text)
	}
}

// botpressProxy forwards caller requests to the Botpress Admin API with the
// stored token and workspace header.
type botpressProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBotpressProxy() *botpressProxy {
	return &botpressProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "authorization", "Bearer " + apiKey },
		},
		baseURL: botpressAPIBaseURL,
	}
}

func (p *botpressProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readBotpressCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if req.Headers == nil {
		req.Headers = map[string][]string{}
	}
	for name := range req.Headers {
		if strings.EqualFold(strings.TrimSpace(name), "x-workspace-id") {
			delete(req.Headers, name)
		}
	}
	req.Headers["x-workspace-id"] = []string{credential.WorkspaceID}
	if _, ok := req.Headers["accept"]; !ok {
		req.Headers["accept"] = []string{"application/json"}
	}
	if _, ok := req.Headers["content-type"]; !ok {
		req.Headers["content-type"] = []string{"application/json"}
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Botpress Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
