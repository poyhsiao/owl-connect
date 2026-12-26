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

const smartsheetAPIBaseURL = "https://api.smartsheet.com/2.0"

type smartsheetExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmartsheetExecutor() *smartsheetExecutor {
	return &smartsheetExecutor{client: http.DefaultClient, baseURL: smartsheetAPIBaseURL}
}

func (e *smartsheetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Smartsheet", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	switch strings.TrimPrefix(req.ActionID, "smartsheet.") {
	case "list_sheets":
		path = "/sheets"
		smartsheetSetQuery(query, input, "includeAll", "modifiedSince", "page", "pageSize")
	case "get_sheet":
		id, err := smartsheetPositiveInt(input, "sheetId")
		if err != nil {
			return nil, err
		}
		path = "/sheets/" + strconv.Itoa(id)
		smartsheetSetQuery(query, input, "include", "exclude", "columnIds", "rowIds", "rowNumbers", "filterId",
			"ifVersionAfter", "level", "rowsModifiedSince", "page", "pageSize")
	case "add_rows":
		id, err := smartsheetPositiveInt(input, "sheetId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/sheets/"+strconv.Itoa(id)+"/rows"
		body, err = smartsheetRows(input["rows"])
		if err != nil {
			return nil, err
		}
		smartsheetSetQuery(query, input, "allowPartialSuccess", "overrideValidation")
	case "update_rows":
		id, err := smartsheetPositiveInt(input, "sheetId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/sheets/"+strconv.Itoa(id)+"/rows"
		rows, err := smartsheetRows(input["rows"])
		if err != nil {
			return nil, err
		}
		for _, item := range rows {
			row, _ := item.(map[string]any)
			if _, err := smartsheetPositiveInt(map[string]any{"rows[].id": row["id"]}, "rows[].id"); err != nil {
				return nil, err
			}
		}
		body = rows
		smartsheetSetQuery(query, input, "allowPartialSuccess", "overrideValidation")
	case "delete_rows":
		id, err := smartsheetPositiveInt(input, "sheetId")
		if err != nil {
			return nil, err
		}
		ids, ok := input["rowIds"].([]any)
		if !ok || len(ids) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rowIds must be a non-empty array")
		}
		values := make([]string, 0, len(ids))
		for _, item := range ids {
			value, err := smartsheetPositiveInt(map[string]any{"rowIds[]": item}, "rowIds[]")
			if err != nil {
				return nil, err
			}
			values = append(values, strconv.Itoa(value))
		}
		method, path = http.MethodDelete, "/sheets/"+strconv.Itoa(id)+"/rows"
		query.Set("ids", strings.Join(values, ","))
		smartsheetSetQuery(query, input, "ignoreRowsNotFound")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{
		"Authorization":                 "Bearer " + secret,
		"smartsheet-integration-source": "AI,OOMOL,oomol-connect",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Smartsheet")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if req.ActionID == "smartsheet.delete_rows" || req.ActionID == "smartsheet.add_rows" || req.ActionID == "smartsheet.update_rows" {
			return map[string]any{"rows": []any{}}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Smartsheet returned a non-object JSON response.")
	}
	switch strings.TrimPrefix(req.ActionID, "smartsheet.") {
	case "list_sheets":
		return map[string]any{
			"page":   smartsheetPage(record),
			"sheets": smartsheetArray(record["data"]),
			"raw":    record,
		}, nil
	case "get_sheet":
		return map[string]any{"sheet": record}, nil
	case "delete_rows":
		return map[string]any{"message": record["message"], "resultCode": record["resultCode"], "deletedRowIds": query["ids"], "raw": record}, nil
	default:
		return map[string]any{
			"message":    record["message"],
			"resultCode": record["resultCode"],
			"version":    record["version"],
			"rows":       smartsheetArray(record["result"]),
			"raw":        record,
		}, nil
	}
}

func smartsheetRows(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "rows must be a non-empty array")
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "each row must be an object")
		}
	}
	return items, nil
}

func smartsheetPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", name)
	}
	return value, nil
}

func smartsheetSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		value := input[name]
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(name, typed)
			}
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		case int, float64:
			query.Set(name, providers.ProviderStringValue(typed))
		}
	}
}

func smartsheetPage(record map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"pageNumber", "pageSize", "totalPages", "totalCount"} {
		out[key] = record[key]
	}
	return out
}

func smartsheetArray(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	return []any{}
}
