package productivity

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ninoxAPIBaseURL = "https://api.ninox.com/v1"

type ninoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNinoxExecutor() *ninoxExecutor {
	return &ninoxExecutor{client: http.DefaultClient, baseURL: ninoxAPIBaseURL}
}

var ninoxActionNames = map[string]bool{
	"ninox.list_workspaces": true,
	"ninox.get_workspace":   true,
	"ninox.list_databases":  true,
	"ninox.get_database":    true,
	"ninox.list_tables":     true,
	"ninox.get_table":       true,
	"ninox.list_records":    true,
	"ninox.get_record":      true,
	"ninox.search_record":   true,
	"ninox.save_records":    true,
	"ninox.delete_record":   true,
	"ninox.delete_records":  true,
}

func (e *ninoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !ninoxActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ninox", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "ninox.list_workspaces":
		path = "/teams"
	case "ninox.get_workspace":
		teamID, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		path = "/teams/" + providers.JSEncode(teamID)
	case "ninox.list_databases":
		teamID, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		path = "/teams/" + providers.JSEncode(teamID) + "/databases"
	case "ninox.get_database":
		teamID, databaseID, err := ninoxTeamDatabase(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/teams/" + providers.JSEncode(teamID) + "/databases/" + providers.JSEncode(databaseID)
	case "ninox.list_tables":
		teamID, databaseID, err := ninoxTeamDatabase(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/teams/" + providers.JSEncode(teamID) + "/databases/" + providers.JSEncode(databaseID) + "/tables"
	case "ninox.get_table":
		teamID, databaseID, err := ninoxTeamDatabase(req.Input)
		if err != nil {
			return nil, err
		}
		tableID, err := providers.ProviderInputString(req.Input, "tableId")
		if err != nil {
			return nil, err
		}
		path = "/teams/" + providers.JSEncode(teamID) + "/databases/" + providers.JSEncode(databaseID) + "/tables/" + providers.JSEncode(tableID)
	case "ninox.list_records", "ninox.get_record", "ninox.search_record", "ninox.save_records", "ninox.delete_record", "ninox.delete_records":
		tablePath, err := ninoxTablePath(req.Input)
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "ninox.list_records":
			path = tablePath + "/records"
			if choiceStyle := providers.ProviderOptionalString(req.Input, "choiceStyle"); choiceStyle != "" {
				query.Set("choiceStyle", choiceStyle)
			}
		case "ninox.get_record":
			recordID, err := ninoxPositiveInt(req.Input, "recordId")
			if err != nil {
				return nil, err
			}
			path = tablePath + "/records/" + strconv.Itoa(recordID)
			ninoxSetOptionalQuery(query, req.Input, "choiceStyle")
			ninoxSetOptionalQuery(query, req.Input, "style")
		case "ninox.search_record":
			filters, ok := req.Input["filters"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an object.")
			}
			method, path = http.MethodPost, tablePath+"/record"
			ninoxSetOptionalQuery(query, req.Input, "style")
			ninoxSetOptionalQuery(query, req.Input, "dateStyle")
			ninoxSetOptionalQuery(query, req.Input, "choiceStyle")
			body = map[string]any{"filters": filters}
		case "ninox.save_records":
			records, ok := req.Input["records"].([]any)
			if !ok || len(records) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "records must be a non-empty array.")
			}
			method, path, body = http.MethodPost, tablePath+"/records", records
		case "ninox.delete_record":
			recordID, err := ninoxPositiveInt(req.Input, "recordId")
			if err != nil {
				return nil, err
			}
			method, path = http.MethodDelete, tablePath+"/records/"+strconv.Itoa(recordID)
		case "ninox.delete_records":
			rawIDs, ok := req.Input["recordIds"].([]any)
			if !ok || len(rawIDs) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recordIds must be a non-empty array.")
			}
			ids := make([]int, 0, len(rawIDs))
			for _, item := range rawIDs {
				id, ok := ninoxInt(item)
				if !ok || id <= 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "recordIds must contain positive integers.")
				}
				ids = append(ids, id)
			}
			method, path, body = http.MethodDelete, tablePath+"/records", ids
		}
	}

	fullURL := e.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     fullURL,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json", "content-type": "application/json"},
		Body:    body,
	}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, call, secret)
	if err != nil {
		return nil, err
	}

	return ninoxActionResult(req.ActionID, payload, body), nil
}

func ninoxActionResult(action string, payload, body any) any {
	switch action {
	case "ninox.list_workspaces":
		return map[string]any{"workspaces": ninoxArray(payload)}
	case "ninox.get_workspace", "ninox.get_database", "ninox.get_table", "ninox.get_record":
		object, ok := payload.(map[string]any)
		if !ok {
			return map[string]any{}
		}
		return map[string]any{strings.TrimPrefix(action, "ninox.get_"): object}
	case "ninox.list_databases":
		return map[string]any{"databases": ninoxArray(payload)}
	case "ninox.list_tables":
		return map[string]any{"tables": ninoxArray(payload)}
	case "ninox.list_records", "ninox.save_records":
		return map[string]any{"records": ninoxArray(payload)}
	case "ninox.search_record":
		records := ninoxArray(payload)
		if len(records) == 0 {
			return map[string]any{"record": nil}
		}
		return map[string]any{"record": records[0]}
	case "ninox.delete_record":
		return map[string]any{"deleted": true}
	case "ninox.delete_records":
		count := 0
		if ids, ok := body.([]int); ok {
			count = len(ids)
		}
		return map[string]any{"deletedCount": count}
	default:
		return payload
	}
}

func ninoxArray(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	if value == nil {
		return []any{}
	}
	return []any{value}
}

func ninoxSetOptionalQuery(query url.Values, input map[string]any, name string) {
	if value := providers.ProviderOptionalString(input, name); value != "" {
		query.Set(name, value)
	}
}

func ninoxTeamDatabase(input map[string]any) (string, string, error) {
	teamID, err := providers.ProviderInputString(input, "teamId")
	if err != nil {
		return "", "", err
	}
	databaseID, err := providers.ProviderInputString(input, "databaseId")
	if err != nil {
		return "", "", err
	}

	return teamID, databaseID, nil
}

func ninoxTablePath(input map[string]any) (string, error) {
	teamID, databaseID, err := ninoxTeamDatabase(input)
	if err != nil {
		return "", err
	}
	tableID, err := providers.ProviderInputString(input, "tableId")
	if err != nil {
		return "", err
	}

	return "/teams/" + providers.JSEncode(teamID) + "/databases/" + providers.JSEncode(databaseID) + "/tables/" + providers.JSEncode(tableID), nil
}

func ninoxPositiveInt(input map[string]any, name string) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || id <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return id, nil
}

func ninoxInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case float64:
		if typed == math.Trunc(typed) {
			return int(typed), true
		}
	}

	return 0, false
}
