package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fellowDefaultBaseURL = "https://{subdomain}.fellow.app"

type fellowExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFellowExecutor() *fellowExecutor {
	return &fellowExecutor{client: http.DefaultClient, baseURL: fellowDefaultBaseURL}
}

func (e *fellowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey    string `json:"apiKey"`
		Subdomain string `json:"subdomain"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Fellow Connection credential must be JSON with apiKey and subdomain.")
	}
	subdomain, err := fellowNormalizeSubdomain(credential.Subdomain)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	secret := credential.APIKey
	baseURL := strings.ReplaceAll(strings.TrimRight(e.baseURL, "/"), "{subdomain}", subdomain)

	method := http.MethodGet
	path := ""
	var body map[string]any
	wrapper := ""

	switch req.ActionID {
	case "fellow.get_current_user":
		path = "/api/v1/me"
	case "fellow.list_notes", "fellow.list_action_items":
		method = http.MethodPost
		if req.ActionID == "fellow.list_notes" {
			path, wrapper = "/api/v1/notes", "notes"
		} else {
			path, wrapper = "/api/v1/action_items", "action_items"
		}
		body = fellowCompact(req.Input)
	case "fellow.get_note":
		id, err := providers.ProviderInputString(req.Input, "note_id")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/api/v1/note/"+providers.JSEncode(id), "note"
	case "fellow.get_action_item":
		id, err := providers.ProviderInputString(req.Input, "action_item_id")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/api/v1/action_item/"+providers.JSEncode(id), "action_item"
	case "fellow.mark_action_item_complete":
		id, err := providers.ProviderInputString(req.Input, "action_item_id")
		if err != nil {
			return nil, err
		}
		completed, ok := req.Input["completed"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "completed must be a boolean.")
		}
		method, path, wrapper = http.MethodPost, "/api/v1/action_item/"+providers.JSEncode(id)+"/complete", "action_item"
		body = map[string]any{"completed": completed}
	case "fellow.archive_action_item":
		id, err := providers.ProviderInputString(req.Input, "action_item_id")
		if err != nil {
			return nil, err
		}
		method, path, wrapper = http.MethodPost, "/api/v1/action_item/"+providers.JSEncode(id)+"/archive", "action_item"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     baseURL + path,
		Headers: map[string]string{"X-API-KEY": secret},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, isRecord := value.(map[string]any)
	if !isRecord {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Fellow returned a non-object JSON response.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(fellowErrorMessage(record), secret))
	}
	if wrapper == "" {
		return record, nil
	}
	child, ok := record[wrapper].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Fellow "+wrapper+" response is invalid.")
	}

	return map[string]any{wrapper: child}, nil
}

func fellowNormalizeSubdomain(value string) (string, error) {
	subdomain := strings.ToLower(strings.TrimSpace(value))
	if subdomain == "" || len(subdomain) > 63 || subdomain[0] == '-' || subdomain[len(subdomain)-1] == '-' {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Fellow subdomain must be a single workspace subdomain label.")
	}
	for i := range len(subdomain) {
		char := subdomain[i]
		isDigit := char >= '0' && char <= '9'
		isLower := char >= 'a' && char <= 'z'
		if !isDigit && !isLower && char != '-' {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Fellow subdomain must be a single workspace subdomain label.")
		}
	}

	return subdomain, nil
}

func fellowCompact(input map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range input {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func fellowErrorMessage(record map[string]any) string {
	for _, key := range []string{"detail", "message", "error", "code"} {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		for _, key := range []string{"detail", "message", "title", "code"} {
			if value, ok := nested[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}

	return ""
}
