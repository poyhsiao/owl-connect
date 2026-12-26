package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const turbotPipesBaseURL = "https://pipes.turbot.com/api/latest"

type turbotPipesCredential struct {
	APIKey          string `json:"apiKey"`
	UserHandle      string `json:"userHandle"`
	WorkspaceHandle string `json:"workspaceHandle"`
}

type turbotPipesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTurbotPipesExecutor() *turbotPipesExecutor {
	return &turbotPipesExecutor{client: http.DefaultClient, baseURL: turbotPipesBaseURL}
}

func (e *turbotPipesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "turbot_pipes.execute_query" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential turbotPipesCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Turbot Pipes Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Turbot Pipes Connection credential requires an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	userHandle := strings.TrimSpace(credential.UserHandle)
	workspaceHandle := strings.TrimSpace(credential.WorkspaceHandle)
	if userHandle == "" || workspaceHandle == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Turbot Pipes Connection credential requires userHandle and workspaceHandle.")
	}
	sql, err := providers.ProviderInputString(input, "sql")
	if err != nil {
		return nil, err
	}

	path := "/user/" + providers.JSEncode(userHandle) + "/workspace/" + providers.JSEncode(workspaceHandle) + "/query"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Body:   map[string]any{"sql": sql},
		Headers: map[string]string{
			"authorization": "Bearer " + credential.APIKey,
			"accept":        "application/json",
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status < 200 || status >= 300 {
				return nil, providers.ProviderRedactError(turbotPipesStatusError(status, nil), credential.APIKey)
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "Turbot Pipes returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(turbotPipesStatusError(status, payload), credential.APIKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Turbot Pipes returned invalid JSON.")
	}
	return turbotPipesNormalizeQuery(record), nil
}

func turbotPipesStatusError(status int, payload any) error {
	message := "Turbot Pipes request failed with " + strconv.Itoa(status)
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail", "title"} {
			if text, ok := record[key].(string); ok && text != "" {
				message = text
			}
		}
		if nested, ok := record["error"].(map[string]any); ok {
			for _, key := range []string{"message", "detail", "title"} {
				if text, ok := nested[key].(string); ok && text != "" {
					message = text
				}
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func turbotPipesNormalizeQuery(record map[string]any) map[string]any {
	var rawRows []any
	for _, key := range []string{"rows", "data", "items"} {
		if items, ok := record[key].([]any); ok {
			rawRows = items
			break
		}
	}
	rows := make([]any, 0, len(rawRows))
	for _, item := range rawRows {
		if object, ok := item.(map[string]any); ok {
			rows = append(rows, object)
		} else {
			rows = append(rows, map[string]any{"value": item})
		}
	}
	rowCount := len(rows)
	if value, ok := providers.ProviderInteger(record["row_count"]); ok {
		rowCount = value
	} else if value, ok := providers.ProviderInteger(record["rowCount"]); ok {
		rowCount = value
	}
	var columnSource []any
	for _, key := range []string{"columns", "fields"} {
		if items, ok := record[key].([]any); ok {
			columnSource = items
			break
		}
	}
	columns := make([]any, 0)
	if columnSource != nil {
		for _, item := range columnSource {
			object, ok := item.(map[string]any)
			if !ok {
				columns = append(columns, map[string]any{"name": providers.ProviderQueryString(item), "type": nil})
				continue
			}
			name := turbotPipesFirstString(object, "name", "column_name")
			columnType := turbotPipesFirstString(object, "type", "data_type")
			columns = append(columns, map[string]any{"name": name, "type": columnType})
		}
	} else if len(rows) > 0 {
		if first, ok := rows[0].(map[string]any); ok {
			for key := range first {
				columns = append(columns, map[string]any{"name": key, "type": nil})
			}
		}
	}
	var meta any
	if object, ok := record["meta"].(map[string]any); ok {
		meta = object
	} else if object, ok := record["metadata"].(map[string]any); ok {
		meta = object
	}
	return map[string]any{"rows": rows, "rowCount": rowCount, "columns": columns, "meta": meta, "raw": record}
}

func turbotPipesFirstString(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return nil
}
