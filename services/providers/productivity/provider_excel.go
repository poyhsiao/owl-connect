package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const excelAPIBaseURL = "https://graph.microsoft.com/v1.0"

type ExcelRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var excelRequiredFields = map[string][]string{
	"excel.add_table":                []string{"itemId", "address", "hasHeaders"},
	"excel.add_table_column":         []string{"itemId", "tableId"},
	"excel.add_table_row":            []string{"itemId", "tableId", "values"},
	"excel.add_worksheet":            []string{"itemId"},
	"excel.apply_table_filter":       []string{"itemId", "tableId", "columnId", "criteria"},
	"excel.apply_table_sort":         []string{"itemId", "tableId", "fields"},
	"excel.clear_range":              []string{"itemId", "worksheetId", "address"},
	"excel.clear_table_filter":       []string{"itemId", "tableId", "columnId"},
	"excel.convert_table_to_range":   []string{"itemId", "tableId"},
	"excel.create_session":           []string{"itemId"},
	"excel.create_workbook":          []string{"path"},
	"excel.delete_table_column":      []string{"itemId", "tableId", "columnId"},
	"excel.delete_table_row":         []string{"itemId", "tableId", "rowIndex"},
	"excel.delete_worksheet":         []string{"itemId", "worksheetId"},
	"excel.get_range":                []string{"itemId", "worksheetId", "address"},
	"excel.get_table_column":         []string{"itemId", "tableId", "columnId"},
	"excel.get_workbook":             []string{"itemId"},
	"excel.get_worksheet":            []string{"itemId", "worksheetId"},
	"excel.get_worksheet_used_range": []string{"itemId", "worksheetId"},
	"excel.insert_range":             []string{"itemId", "worksheetId", "address", "shift"},
	"excel.list_drive_item_children": nil,
	"excel.list_table_columns":       []string{"itemId", "tableId"},
	"excel.list_table_rows":          []string{"itemId", "tableId"},
	"excel.list_tables":              []string{"itemId"},
	"excel.list_worksheets":          []string{"itemId"},
	"excel.merge_cells":              []string{"itemId", "worksheetId", "address"},
	"excel.search_files":             []string{"query"},
	"excel.sort_range":               []string{"itemId", "worksheetId", "address", "fields"},
	"excel.update_range":             []string{"itemId", "worksheetId", "address"},
	"excel.update_table":             []string{"itemId", "tableId"},
	"excel.update_worksheet":         []string{"itemId", "worksheetId"},
}

var excelRoutes = map[string]ExcelRoute{
	"excel.add_table": {
		Method: "POST",
		Path:   "/{workbook}/worksheets/{worksheetId}/tables",
		PathMap: map[string]string{
			"{worksheetId}": "worksheetId",
		},
		Body: []string{"address", "hasHeaders"},
	},
	"excel.add_table_column": {
		Method: "POST",
		Path:   "/{workbook}/tables/{tableId}/columns",
		PathMap: map[string]string{
			"{tableId}": "tableId",
		},
		Body: []string{"index", "values"},
	},
	"excel.add_table_row": {
		Method: "POST",
		Path:   "/{workbook}/tables/{tableId}/rows",
		PathMap: map[string]string{
			"{tableId}": "tableId",
		},
		Body: []string{"values", "index"},
	},
	"excel.add_worksheet": {
		Method: "POST",
		Path:   "/{workbook}/worksheets",
		Body:   []string{"name"},
	},
	"excel.apply_table_filter": {
		Method: "POST",
		Path:   "/{workbook}/tables/{tableId}/columns/{columnId}/filter",
		PathMap: map[string]string{
			"{columnId}": "columnId",
			"{tableId}":  "tableId",
		},
		Body: []string{"criteria"},
	},
	"excel.apply_table_sort": {
		Method: "POST",
		Path:   "/{workbook}/tables/{tableId}/sort",
		PathMap: map[string]string{
			"{tableId}": "tableId",
		},
		Body: []string{"fields", "matchCase", "method"},
	},
	"excel.clear_range": {
		Method: "POST",
		Path:   "/{workbook}/worksheets/{worksheetId}/range(address='{address}')/clear",
		PathMap: map[string]string{
			"{address}":     "address",
			"{worksheetId}": "worksheetId",
		},
		Body: []string{"applyTo"},
	},
	"excel.clear_table_filter": {
		Method: "POST",
		Path:   "/{workbook}/tables/{tableId}/columns/{columnId}/filter/clear",
		PathMap: map[string]string{
			"{columnId}": "columnId",
			"{tableId}":  "tableId",
		},
	},
	"excel.convert_table_to_range": {
		Method: "POST",
		Path:   "/{workbook}/tables/{tableId}/convertToRange",
		PathMap: map[string]string{
			"{tableId}": "tableId",
		},
	},
	"excel.create_session": {
		Method: "POST",
		Path:   "/{workbook}/createSession",
		Body:   []string{"persistChanges"},
	},
	"excel.create_workbook": {
		Method: "POST",
		Path:   "/{drive}/root/children",
		Body:   []string{"path", "driveId", "drive_id", "worksheetData", "worksheet_data", "worksheetNames", "worksheet_names"},
	},
	"excel.delete_table_column": {
		Method: "DELETE",
		Path:   "/{workbook}/tables/{tableId}/columns/{columnId}",
		PathMap: map[string]string{
			"{columnId}": "columnId",
			"{tableId}":  "tableId",
		},
	},
	"excel.delete_table_row": {
		Method: "DELETE",
		Path:   "/{workbook}/tables/{tableId}/rows/{rowIndex}",
		PathMap: map[string]string{
			"{rowIndex}": "rowIndex",
			"{tableId}":  "tableId",
		},
	},
	"excel.delete_worksheet": {
		Method: "DELETE",
		Path:   "/{workbook}/worksheets/{worksheetId}",
		PathMap: map[string]string{
			"{worksheetId}": "worksheetId",
		},
	},
	"excel.get_range": {
		Method: "GET",
		Path:   "/{workbook}/worksheets/{worksheetId}/range(address='{address}')",
		PathMap: map[string]string{
			"{address}":     "address",
			"{worksheetId}": "worksheetId",
		},
	},
	"excel.get_table_column": {
		Method: "GET",
		Path:   "/{workbook}/tables/{tableId}/columns/{columnId}",
		PathMap: map[string]string{
			"{columnId}": "columnId",
			"{tableId}":  "tableId",
		},
	},
	"excel.get_workbook": {
		Method: "GET",
		Path:   "/{workbook}",
		Query:  []string{"expand"},
	},
	"excel.get_worksheet": {
		Method: "GET",
		Path:   "/{workbook}/worksheets/{worksheetId}",
		PathMap: map[string]string{
			"{worksheetId}": "worksheetId",
		},
	},
	"excel.get_worksheet_used_range": {
		Method: "GET",
		Path:   "/{workbook}/worksheets/{worksheetId}/usedRange(valuesOnly={valuesOnly})",
		PathMap: map[string]string{
			"{worksheetId}": "worksheetId",
		},
		Query: []string{"valuesOnly"},
	},
	"excel.insert_range": {
		Method: "POST",
		Path:   "/{workbook}/worksheets/{worksheetId}/range(address='{address}')/insert",
		PathMap: map[string]string{
			"{address}":     "address",
			"{worksheetId}": "worksheetId",
		},
		Body: []string{"shift"},
	},
	"excel.list_drive_item_children": {
		Method: "GET",
		Path:   "/{drive}/items/{itemId}/children",
		PathMap: map[string]string{
			"{itemId}": "itemId",
		},
		Query: []string{"top", "select"},
	},
	"excel.list_table_columns": {
		Method: "GET",
		Path:   "/{workbook}/tables/{tableId}/columns",
		PathMap: map[string]string{
			"{tableId}": "tableId",
		},
	},
	"excel.list_table_rows": {
		Method: "GET",
		Path:   "/{workbook}/tables/{tableId}/rows",
		PathMap: map[string]string{
			"{tableId}": "tableId",
		},
	},
	"excel.list_tables": {
		Method: "GET",
		Path:   "/{workbook}/tables",
		Query:  []string{"worksheetId"},
	},
	"excel.list_worksheets": {
		Method: "GET",
		Path:   "/{workbook}/worksheets",
	},
	"excel.merge_cells": {
		Method: "POST",
		Path:   "/{workbook}/worksheets/{worksheetId}/range(address='{address}')/merge",
		PathMap: map[string]string{
			"{address}":     "address",
			"{worksheetId}": "worksheetId",
		},
		Body: []string{"across"},
	},
	"excel.search_files": {
		Method: "GET",
		Path:   "/{drive}/root/search",
		Query:  []string{"query", "top", "fileExtensions"},
	},
	"excel.sort_range": {
		Method: "POST",
		Path:   "/{workbook}/worksheets/{worksheetId}/range(address='{address}')/sort",
		PathMap: map[string]string{
			"{address}":     "address",
			"{worksheetId}": "worksheetId",
		},
		Body: []string{"fields", "matchCase", "hasHeaders", "orientation", "method"},
	},
	"excel.update_range": {
		Method: "PATCH",
		Path:   "/{workbook}/worksheets/{worksheetId}/range(address='{address}')",
		PathMap: map[string]string{
			"{address}":     "address",
			"{worksheetId}": "worksheetId",
		},
		Body: []string{"values", "formulas", "formulasLocal", "formulasR1C1", "numberFormat", "rowHidden", "columnHidden"},
	},
	"excel.update_table": {
		Method: "PATCH",
		Path:   "/{workbook}/tables/{tableId}",
		PathMap: map[string]string{
			"{tableId}": "tableId",
		},
		Body: []string{"name", "style", "showTotals", "showHeaders"},
	},
	"excel.update_worksheet": {
		Method: "PATCH",
		Path:   "/{workbook}/worksheets/{worksheetId}",
		PathMap: map[string]string{
			"{worksheetId}": "worksheetId",
		},
		Body: []string{"name", "position", "visibility"},
	},
}

type ExcelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewExcelExecutor() *ExcelExecutor {
	return &ExcelExecutor{client: http.DefaultClient, baseURL: excelAPIBaseURL}
}

func (e *ExcelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := excelRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Excel")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range excelRequiredFields[req.ActionID] {
		if err := excelRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := excelRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	drive := "me/drive"
	if driveID := providers.ProviderOptionalString(input, "driveId"); driveID != "" && driveID != "me" {
		drive = "drives/" + providers.JSEncode(driveID)
	}
	path = strings.ReplaceAll(path, "{drive}", drive)
	if strings.Contains(path, "{workbook}") {
		if err := excelRequireField(input, "itemId"); err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{workbook}", drive+"/items/"+providers.JSEncode(providers.ProviderOptionalString(input, "itemId"))+"/workbook")
	}
	if path == "/me/drive/items/{itemId}/children" && providers.ProviderOptionalString(input, "itemId") == "" {
		path = "/me/drive/root/children"
	}

	for _, key := range route.PathKeys {
		value, err := excelPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := excelPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := excelBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(excelStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Excel"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Excel"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func excelBuildBody(input map[string]any, route ExcelRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func excelRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func excelPathValue(input map[string]any, name string) (string, error) {
	if err := excelRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func excelStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
