package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const memAPIBaseURL = "https://api.mem.ai/v2"

type memExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMemExecutor() *memExecutor {
	return &memExecutor{client: http.DefaultClient, baseURL: memAPIBaseURL}
}

func (e *memExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "mem.create_note", "mem.list_notes", "mem.read_note", "mem.search_notes",
		"mem.update_note", "mem.trash_note", "mem.restore_note", "mem.delete_note":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mem", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "mem.create_note":
		if err := memValidateContent(req.Input["content"]); err != nil {
			return nil, err
		}
		if err := memValidateCollectionTitles(req.Input["collection_titles"]); err != nil {
			return nil, err
		}
		return e.call(ctx, auth, secret, http.MethodPost, "/notes", nil, req.Input)

	case "mem.list_notes":
		query := memScalarQuery(req.Input)
		return e.call(ctx, auth, secret, http.MethodGet, "/notes", query, nil)

	case "mem.read_note":
		noteID, err := memNotePath(req.Input)
		if err != nil {
			return nil, err
		}
		return e.call(ctx, auth, secret, http.MethodGet, noteID, nil, nil)

	case "mem.search_notes":
		queryText, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(queryText) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query must contain at least one non-whitespace character.")
		}
		offset, hasOffset, err := providers.ProviderOptionalInt(req.Input, "offset")
		if err != nil {
			return nil, err
		}
		snapshotID := providers.ProviderOptionalString(req.Input, "snapshot_id")
		if hasOffset && offset > 0 && snapshotID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "snapshot_id is required when offset is greater than 0.")
		}
		query := url.Values{}
		for _, name := range []string{"limit", "offset", "snapshot_id"} {
			if value := memScalarString(req.Input[name]); value != "" {
				query.Set(name, value)
			}
		}
		body := make(map[string]any)
		for name, value := range req.Input {
			if name == "limit" || name == "offset" || name == "snapshot_id" {
				continue
			}
			body[name] = value
		}
		return e.call(ctx, auth, secret, http.MethodPost, "/notes/search", query, body)

	case "mem.update_note":
		if err := memValidateContent(req.Input["content"]); err != nil {
			return nil, err
		}
		noteID, err := memNotePath(req.Input)
		if err != nil {
			return nil, err
		}
		body := make(map[string]any)
		for name, value := range req.Input {
			if name == "note_id" {
				continue
			}
			body[name] = value
		}
		return e.call(ctx, auth, secret, http.MethodPatch, noteID, nil, body)

	case "mem.trash_note", "mem.restore_note", "mem.delete_note":
		noteID, err := memNotePath(req.Input)
		if err != nil {
			return nil, err
		}
		method, suffix := http.MethodPost, ""
		switch req.ActionID {
		case "mem.trash_note":
			suffix = "/trash"
		case "mem.restore_note":
			suffix = "/restore"
		default:
			method = http.MethodDelete
		}
		return e.call(ctx, auth, secret, method, noteID+suffix, nil, nil)
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func (e *memExecutor) call(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body any) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		message := memErrorMessage(payload)
		if message == "" {
			message = "Mem request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return payload, nil
}

func memErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errObject, ok := object["error"].(map[string]any); ok {
		if text, ok := errObject["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if text, ok := object["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return ""
}

func memNotePath(input map[string]any) (string, error) {
	noteID, err := providers.ProviderInputString(input, "note_id")
	if err != nil {
		return "", err
	}
	return "/notes/" + providers.JSEncode(noteID), nil
}

func memScalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return markettimeNumberString(typed)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return boolString(typed)
	default:
		return ""
	}
}

func memScalarQuery(input map[string]any) url.Values {
	query := url.Values{}
	for name, value := range input {
		if text := memScalarString(value); text != "" {
			query.Set(name, text)
		}
	}
	return query
}

func memValidateContent(value any) error {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	if len(text) > 200_000 {
		return contract.Errorf(contract.ErrInvalidInput, "content must not exceed 200000 UTF-8 bytes.")
	}
	return nil
}

func memValidateCollectionTitles(value any) error {
	titles, ok := value.([]any)
	if !ok {
		return nil
	}
	for _, title := range titles {
		text, ok := title.(string)
		if ok && len(text) > 1_000 {
			return contract.Errorf(contract.ErrInvalidInput, "collection title must not exceed 1000 UTF-8 bytes.")
		}
	}
	return nil
}
