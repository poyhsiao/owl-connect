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

const sheetdbBaseURL = "https://sheetdb.io"

type sheetdbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSheetdbExecutor() *sheetdbExecutor {
	return &sheetdbExecutor{client: http.DefaultClient, baseURL: sheetdbBaseURL}
}

type sheetdbCredential struct {
	APIKey string `json:"apiKey"`
	APIID  string `json:"apiId"`
}

func (e *sheetdbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential sheetdbCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SheetDB Connection credential needs an apiKey.")
	}
	apiID := strings.TrimSpace(credential.APIID)
	if apiID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SheetDB Connection credential needs an apiId.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/api/v1/" + providers.JSEncode(apiID)
	query := url.Values{}
	var body any
	secret := strings.TrimSpace(credential.APIKey)

	switch req.ActionID {
	case "sheetdb.list_rows":
		sheetdbReadQuery(query, input)
	case "sheetdb.get_keys":
		path += "/keys"
		sheetdbSetQuery(query, "sheet", input["sheet"])
	case "sheetdb.get_document_name":
		path += "/name"
	case "sheetdb.count_rows":
		path += "/count"
		sheetdbSetQuery(query, "sheet", input["sheet"])
	case "sheetdb.search_rows":
		search, _, err := providers.ProviderObject(input, "query")
		if err != nil || len(search) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query must be a non-empty object.")
		}
		if providers.ProviderOptionalString(input, "match") == "any" {
			path += "/search_or"
		} else {
			path += "/search"
		}
		for key, value := range search {
			query.Set(key, providers.ProviderStringValue(value))
		}
		sheetdbReadQuery(query, input)
		sheetdbSetQuery(query, "casesensitive", input["caseSensitive"])
	case "sheetdb.create_rows":
		rows, ok := input["rows"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rows must be a non-empty array.")
		}
		payload := map[string]any{"data": rows}
		for key, field := range map[string]string{"sheet": "sheet", "returnValues": "return_values", "valueInputOption": "mode"} {
			if value, present := input[key]; present && value != nil {
				payload[field] = value
			}
		}
		method = http.MethodPost
		body = payload
	case "sheetdb.update_rows":
		column, err := providers.ProviderInputString(input, "searchColumn")
		if err != nil {
			return nil, err
		}
		value, err := providers.ProviderInputString(input, "searchValue")
		if err != nil {
			return nil, err
		}
		if _, _, err := providers.ProviderObject(input, "data"); err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(column) + "/" + providers.JSEncode(value)
		method = http.MethodPatch
		body = map[string]any{"data": input["data"]}
		if v, present := input["sheet"]; present && v != nil {
			body.(map[string]any)["sheet"] = v
		}
		if v, present := input["valueInputOption"]; present && v != nil {
			body.(map[string]any)["mode"] = v
		}
	case "sheetdb.delete_rows":
		column, err := providers.ProviderInputString(input, "searchColumn")
		if err != nil {
			return nil, err
		}
		value, err := providers.ProviderInputString(input, "searchValue")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(column) + "/" + providers.JSEncode(value)
		sheetdbSetQuery(query, "sheet", input["sheet"])
		method = http.MethodDelete
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "Bearer " + secret, "accept": "application/json", "content-type": "application/json"}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(sheetdbStatusError(status, payload), secret)
	}
	return sheetdbResult(req.ActionID, payload)
}

func sheetdbReadQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"sheet", "limit", "offset", "sort_by", "sort_order", "sort_method", "sort_date_format"} {
		field := key
		switch key {
		case "sort_by":
			field = "sortBy"
		case "sort_order":
			field = "sortOrder"
		case "sort_method":
			field = "sortMethod"
		case "sort_date_format":
			field = "sortDateFormat"
		}
		sheetdbSetQuery(query, key, input[field])
	}
	if cast, ok := input["castNumbers"].([]any); ok {
		parts := []string{}
		for _, item := range cast {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		sheetdbSetQuery(query, "cast_numbers", strings.Join(parts, ","))
	}
	sheetdbSetQuery(query, "mode", input["valueRenderOption"])
}

func sheetdbSetQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	text := providers.ProviderStringValue(value)
	if text != "" {
		query.Set(key, text)
	}
}

func sheetdbStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func sheetdbResult(action string, payload any) (any, error) {
	invalid := contract.Errorf(contract.ErrProviderRequest, "SheetDB returned an invalid response payload.")
	switch action {
	case "sheetdb.list_rows", "sheetdb.search_rows":
		rows, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		for _, row := range rows {
			if _, ok := row.(map[string]any); !ok {
				return nil, invalid
			}
		}
		return map[string]any{"rows": rows}, nil
	case "sheetdb.get_keys":
		keys, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		for _, item := range keys {
			if _, ok := item.(string); !ok {
				return nil, invalid
			}
		}
		return map[string]any{"keys": keys}, nil
	case "sheetdb.get_document_name":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		name, ok := record["name"].(string)
		if !ok || name == "" {
			return nil, invalid
		}
		return map[string]any{"documentName": name}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, invalid
	}
	field := "created"
	if action == "sheetdb.update_rows" {
		field = "updated"
	} else if action == "sheetdb.delete_rows" {
		field = "deleted"
	} else if action == "sheetdb.count_rows" {
		field = "rows"
	}
	count, ok := providers.ProviderInteger(record[field])
	if !ok || count < 0 {
		return nil, invalid
	}
	out := map[string]any{field: count}
	if action == "sheetdb.count_rows" {
		out["count"] = count
		delete(out, "rows")
	}
	if action == "sheetdb.create_rows" {
		if rows, ok := record["rows"].([]any); ok {
			out["rows"] = rows
		}
	}
	return out, nil
}
