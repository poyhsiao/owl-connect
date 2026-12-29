package productivity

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

const mementoAPIBaseURL = "https://api.mementodatabase.com/v1"

type mementoDatabaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMementoDatabaseExecutor() *mementoDatabaseExecutor {
	return &mementoDatabaseExecutor{client: http.DefaultClient, baseURL: mementoAPIBaseURL}
}

func (e *mementoDatabaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "memento_database.list_libraries", "memento_database.get_library",
		"memento_database.list_entries", "memento_database.get_entry",
		"memento_database.search_entries", "memento_database.create_entry",
		"memento_database.update_entry", "memento_database.delete_entry":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Memento Database", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}

	path, method := "/libraries", http.MethodGet
	var body any
	query := url.Values{}
	if req.ActionID != "memento_database.list_libraries" {
		libraryID, err := mementoPathSegment(req.Input, "libraryId")
		if err != nil {
			return nil, err
		}
		path += "/" + libraryID
	}
	switch req.ActionID {
	case "memento_database.list_entries", "memento_database.create_entry", "memento_database.get_entry",
		"memento_database.update_entry", "memento_database.delete_entry":
		path += "/entries"
	}
	switch req.ActionID {
	case "memento_database.get_entry", "memento_database.update_entry", "memento_database.delete_entry":
		entryID, err := mementoPathSegment(req.Input, "entryId")
		if err != nil {
			return nil, err
		}
		path += "/" + entryID
	case "memento_database.search_entries":
		path += "/search"
		text, err := providers.ProviderInputString(req.Input, "q")
		if err != nil {
			return nil, err
		}
		query.Set("q", text)
	}
	switch req.ActionID {
	case "memento_database.list_entries", "memento_database.search_entries":
		query.Set("fields", providers.ProviderOptionalString(req.Input, "fields"))
		if query.Get("fields") == "" {
			query.Set("fields", "*all")
		}
		for _, key := range []string{"pageSize", "pageToken", "startRevision"} {
			if text := mementoScalarString(req.Input[key]); text != "" {
				query.Set(key, text)
			}
		}
	case "memento_database.create_entry":
		method = http.MethodPost
		body = map[string]any{"fields": req.Input["fields"]}
	case "memento_database.update_entry":
		method = http.MethodPatch
		body = map[string]any{"fields": req.Input["fields"]}
	case "memento_database.delete_entry":
		method = http.MethodDelete
	}
	query.Set("token", secret)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
		Body:   body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, mementoErrorMessage(raw, status)), secret)
	}
	if method == http.MethodDelete && status == http.StatusNoContent {
		return map[string]any{"success": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Memento Database response was not an object.")
	}
	return object, nil
}

func mementoPathSegment(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "resource IDs cannot be dot path segments.")
	}
	return providers.JSEncode(value), nil
}

func mementoErrorMessage(raw []byte, status int) string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil {
		for _, key := range []string{"message", "error"} {
			if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if nested, ok := payload["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Memento Database HTTP " + strconv.Itoa(status)
}

func mementoScalarString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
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
