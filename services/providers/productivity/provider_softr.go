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

const softrAPIBaseURL = "https://tables-api.softr.io/api/v1"

type softrExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSoftrExecutor() *softrExecutor {
	return &softrExecutor{client: http.DefaultClient, baseURL: softrAPIBaseURL}
}

func (e *softrExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Softr", providers.APIKeyHeader("softr-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "softr.")
	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	var transform func(map[string]any) (any, error)

	softrPathValue := func(name string) (string, error) {
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return "", err
		}
		return providers.JSEncode(value), nil
	}
	databaseID, dbErr := softrPathValue("databaseId")
	tableID, tableErr := softrPathValue("tableId")
	tablePath := "/databases/" + databaseID + "/tables/" + tableID
	recordID, recErr := softrPathValue("recordId")

	switch action {
	case "list_databases":
		path = "/databases"
		transform = softrDataArray("databases")
	case "get_database":
		if dbErr != nil {
			return nil, dbErr
		}
		path = "/databases/" + databaseID
		transform = softrDataObject("database")
	case "list_tables":
		if dbErr != nil {
			return nil, dbErr
		}
		path = "/databases/" + databaseID + "/tables"
		transform = softrDataArray("tables")
	case "get_table":
		if dbErr != nil || tableErr != nil {
			return nil, softrFirstErr(dbErr, tableErr)
		}
		path = tablePath
		transform = softrDataObject("table")
	case "list_table_views":
		if dbErr != nil || tableErr != nil {
			return nil, softrFirstErr(dbErr, tableErr)
		}
		path = tablePath + "/views"
		transform = softrDataArray("views")
	case "get_table_field":
		if dbErr != nil || tableErr != nil {
			return nil, softrFirstErr(dbErr, tableErr)
		}
		fieldID, err := softrPathValue("fieldId")
		if err != nil {
			return nil, err
		}
		path = tablePath + "/fields/" + fieldID
		transform = softrDataObject("field")
	case "list_records":
		if dbErr != nil || tableErr != nil {
			return nil, softrFirstErr(dbErr, tableErr)
		}
		path = tablePath + "/records"
		softrSetQuery(query, input, "offset", "limit", "fieldNames", "viewId")
		transform = softrRecordList
	case "search_records":
		if dbErr != nil || tableErr != nil {
			return nil, softrFirstErr(dbErr, tableErr)
		}
		method, path = http.MethodPost, tablePath+"/records/search"
		softrSetQuery(query, input, "fieldNames")
		fields := map[string]any{}
		for _, key := range []string{"filter", "sort", "paging"} {
			if value, ok := input[key]; ok && value != nil {
				fields[key] = value
			}
		}
		if len(fields) > 0 {
			body = fields
		}
		transform = softrRecordList
	case "get_record":
		if dbErr != nil || tableErr != nil || recErr != nil {
			return nil, softrFirstErr(softrFirstErr(dbErr, tableErr), recErr)
		}
		path = tablePath + "/records/" + recordID
		softrSetQuery(query, input, "fieldNames")
		transform = softrDataObject("record")
	case "create_record":
		if dbErr != nil || tableErr != nil {
			return nil, softrFirstErr(dbErr, tableErr)
		}
		method, path = http.MethodPost, tablePath+"/records"
		softrSetQuery(query, input, "fieldNames")
		fields, ok := input["fields"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an object")
		}
		body = map[string]any{"fields": fields}
		transform = softrDataObject("record")
	case "update_record":
		if dbErr != nil || tableErr != nil || recErr != nil {
			return nil, softrFirstErr(softrFirstErr(dbErr, tableErr), recErr)
		}
		method, path = http.MethodPatch, tablePath+"/records/"+recordID
		softrSetQuery(query, input, "fieldNames")
		fields, ok := input["fields"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an object")
		}
		body = map[string]any{"fields": fields}
		transform = softrDataObject("record")
	case "delete_record":
		if dbErr != nil || tableErr != nil || recErr != nil {
			return nil, softrFirstErr(softrFirstErr(dbErr, tableErr), recErr)
		}
		method, path = http.MethodDelete, tablePath+"/records/"+recordID
		transform = func(map[string]any) (any, error) {
			return map[string]any{"deleted": true, "recordId": input["recordId"]}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"softr-api-key": secret}
	if body != nil {
		headers["content-type"] = "application/json"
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
	if status == http.StatusNoContent {
		return transform(map[string]any{})
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Softr")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if payload == nil {
		record = map[string]any{}
	} else if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Softr returned a non-object response")
	}
	return transform(record)
}

func softrFirstErr(first, second error) error {
	if first != nil {
		return first
	}
	return second
}

func softrSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch typed := input[name].(type) {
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

func softrDataArray(key string) func(map[string]any) (any, error) {
	return func(payload map[string]any) (any, error) {
		items, ok := payload["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Softr returned invalid %s", key)
		}
		return map[string]any{key: items}, nil
	}
}

func softrDataObject(key string) func(map[string]any) (any, error) {
	return func(payload map[string]any) (any, error) {
		data, ok := payload["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Softr returned invalid %s", key)
		}
		return map[string]any{key: data}, nil
	}
}

func softrRecordList(payload map[string]any) (any, error) {
	records, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Softr returned invalid records")
	}
	return map[string]any{"records": records, "metadata": payload["metadata"]}, nil
}
