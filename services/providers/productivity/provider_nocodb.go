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

const nocodbDefaultBaseURL = "https://app.nocodb.com"

type nocodbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNocodbExecutor() *nocodbExecutor {
	return &nocodbExecutor{client: http.DefaultClient}
}

var nocodbActionNames = map[string]bool{
	"nocodb.get_current_user":     true,
	"nocodb.list_bases":           true,
	"nocodb.get_base_schema":      true,
	"nocodb.list_tables":          true,
	"nocodb.create_table":         true,
	"nocodb.get_table_metadata":   true,
	"nocodb.update_table":         true,
	"nocodb.delete_table":         true,
	"nocodb.list_table_views":     true,
	"nocodb.create_table_view":    true,
	"nocodb.create_table_field":   true,
	"nocodb.list_records":         true,
	"nocodb.count_records":        true,
	"nocodb.read_record":          true,
	"nocodb.create_records":       true,
	"nocodb.update_records":       true,
	"nocodb.delete_records":       true,
	"nocodb.list_table_records":   true,
	"nocodb.count_table_records":  true,
	"nocodb.read_table_record":    true,
	"nocodb.create_table_records": true,
	"nocodb.update_table_records": true,
	"nocodb.delete_table_records": true,
	"nocodb.upsert_table_records": true,
}

func (e *nocodbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nocodbActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NocoDB Connection credential is required.")
	}
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NocoDB Connection credential must be JSON.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NocoDB Connection needs an apiKey.")
	}
	validatedBaseURL, err := nocodbValidateBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = validatedBaseURL
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "nocodb.get_current_user":
		path = "/api/v1/auth/user/me"
	case "nocodb.list_bases":
		path = "/api/v2/meta/bases/"
	case "nocodb.get_base_schema":
		baseID, err := providers.ProviderInputString(req.Input, "baseId")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/meta/bases/" + providers.JSEncode(baseID)
	case "nocodb.list_tables":
		baseID, err := providers.ProviderInputString(req.Input, "baseId")
		if err != nil {
			return nil, err
		}
		if sourceID := providers.ProviderOptionalString(req.Input, "sourceId"); sourceID != "" {
			path = "/api/v2/meta/bases/" + providers.JSEncode(baseID) + "/" + providers.JSEncode(sourceID) + "/tables"
		} else {
			path = "/api/v2/meta/bases/" + providers.JSEncode(baseID) + "/tables"
		}
	case "nocodb.create_table":
		baseID, err := providers.ProviderInputString(req.Input, "baseId")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v3/meta/bases/"+providers.JSEncode(baseID)+"/tables"
		body = nocodbCompact(map[string]any{
			"title": title, "description": req.Input["description"],
			"source_id": providers.ProviderOptionalString(req.Input, "sourceId"),
			"meta":      req.Input["meta"], "fields": req.Input["fields"],
		})
	case "nocodb.get_table_metadata":
		tableID, err := providers.ProviderInputString(req.Input, "tableId")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/meta/tables/" + providers.JSEncode(tableID)
	case "nocodb.update_table":
		baseID, tableID, err := nocodbBaseTable(req.Input)
		if err != nil {
			return nil, err
		}
		updateBody := nocodbCompact(map[string]any{
			"title":            providers.ProviderOptionalString(req.Input, "title"),
			"description":      providers.ProviderOptionalString(req.Input, "description"),
			"display_field_id": providers.ProviderOptionalString(req.Input, "displayFieldId"),
			"meta":             req.Input["meta"],
		})
		if len(updateBody) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one of title, description, displayFieldId, or meta is required.")
		}
		body = updateBody
		method, path = http.MethodPatch, "/api/v3/meta/bases/"+providers.JSEncode(baseID)+"/tables/"+providers.JSEncode(tableID)
	case "nocodb.delete_table":
		baseID, tableID, err := nocodbBaseTable(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/api/v3/meta/bases/"+providers.JSEncode(baseID)+"/tables/"+providers.JSEncode(tableID)
	case "nocodb.list_table_views", "nocodb.create_table_view":
		baseID, tableID, err := nocodbBaseTable(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/api/v3/meta/bases/" + providers.JSEncode(baseID) + "/tables/" + providers.JSEncode(tableID) + "/views"
		if req.ActionID == "nocodb.create_table_view" {
			view, ok := req.Input["view"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "view must be an object.")
			}
			method, body = http.MethodPost, view
		}
	case "nocodb.create_table_field":
		baseID, tableID, err := nocodbBaseTable(req.Input)
		if err != nil {
			return nil, err
		}
		field, ok := req.Input["field"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "field must be an object.")
		}
		method, path, body = http.MethodPost, "/api/v3/meta/bases/"+providers.JSEncode(baseID)+"/tables/"+providers.JSEncode(tableID)+"/fields", field
	case "nocodb.list_records", "nocodb.count_records", "nocodb.read_record",
		"nocodb.create_records", "nocodb.update_records", "nocodb.delete_records":
		tableID, err := providers.ProviderInputString(req.Input, "tableId")
		if err != nil {
			return nil, err
		}
		tablePath := "/api/v2/tables/" + providers.JSEncode(tableID) + "/records"
		switch req.ActionID {
		case "nocodb.list_records":
			path = tablePath
			nocodbQuery(query, req.Input, "limit", "offset", "where", "sort", "fields", "viewId", "shuffle")
		case "nocodb.count_records":
			path = tablePath + "/count"
			nocodbQuery(query, req.Input, "where", "viewId")
		case "nocodb.read_record":
			recordID, err := nocodbRecordID(req.Input, "recordId")
			if err != nil {
				return nil, err
			}
			path = tablePath + "/" + providers.JSEncode(recordID)
			nocodbQuery(query, req.Input, "fields")
		case "nocodb.create_records", "nocodb.update_records":
			rows, ok := req.Input["rows"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "rows must be an array of objects.")
			}
			method, path, body = http.MethodPost, tablePath, rows
			if req.ActionID == "nocodb.update_records" {
				method = http.MethodPatch
			}
		case "nocodb.delete_records":
			rows, ok := req.Input["rows"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "rows must be an array of objects.")
			}
			method, path, body = http.MethodDelete, tablePath, rows
		}
	case "nocodb.list_table_records", "nocodb.count_table_records", "nocodb.read_table_record",
		"nocodb.create_table_records", "nocodb.update_table_records", "nocodb.delete_table_records",
		"nocodb.upsert_table_records":
		baseID, tableID, err := nocodbBaseTable(req.Input)
		if err != nil {
			return nil, err
		}
		dataPath := "/api/v3/data/" + providers.JSEncode(baseID) + "/" + providers.JSEncode(tableID)
		switch req.ActionID {
		case "nocodb.list_table_records":
			path = dataPath + "/records"
			nocodbQuery(query, req.Input, "fields", "sort", "where", "page", "nestedPage", "pageSize", "viewId", "linksAsLtar")
		case "nocodb.count_table_records":
			path = dataPath + "/count"
			nocodbQuery(query, req.Input, "where", "viewId")
		case "nocodb.read_table_record":
			recordID, err := nocodbRecordID(req.Input, "recordId")
			if err != nil {
				return nil, err
			}
			path = dataPath + "/records/" + providers.JSEncode(recordID)
			nocodbQuery(query, req.Input, "fields", "linksAsLtar")
		case "nocodb.create_table_records", "nocodb.update_table_records", "nocodb.delete_table_records":
			records, ok := req.Input["records"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "records must be an array of objects.")
			}
			method, path, body = http.MethodPost, dataPath+"/records", records
			switch req.ActionID {
			case "nocodb.update_table_records":
				method = http.MethodPatch
			case "nocodb.delete_table_records":
				method = http.MethodDelete
			}
		case "nocodb.upsert_table_records":
			records, ok := req.Input["records"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "records must be an array of objects.")
			}
			method, path = http.MethodPost, dataPath+"/records/upsert"
			body = map[string]any{"fieldsToMergeOn": req.Input["fieldsToMergeOn"], "records": records}
		}
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"xc-token": credential.APIKey, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: target, Body: body, Headers: headers}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, call, credential.APIKey)
	if err != nil {
		return nil, err
	}

	return nocodbResult(req.ActionID, payload), nil
}

func nocodbResult(action string, payload any) any {
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	switch action {
	case "nocodb.get_current_user":
		return map[string]any{"user": object}
	case "nocodb.list_bases":
		return map[string]any{"bases": nocodbList(object, "bases", "list")}
	case "nocodb.get_base_schema":
		return map[string]any{"base": object}
	case "nocodb.list_tables":
		return map[string]any{"tables": nocodbList(object, "tables", "list")}
	case "nocodb.create_table", "nocodb.update_table":
		return map[string]any{"table": object}
	case "nocodb.create_table_view":
		return map[string]any{"view": object}
	case "nocodb.create_table_field":
		return map[string]any{"field": object}
	case "nocodb.get_table_metadata":
		return map[string]any{"table": object, "columns": nocodbList(object, "columns", "list")}
	case "nocodb.list_table_views":
		return map[string]any{"views": nocodbList(object, "list", "views")}
	case "nocodb.delete_table":
		return map[string]any{"deleted": true}
	case "nocodb.list_records":
		return map[string]any{"rows": nocodbList(object, "list", "rows"), "pageInfo": object["pageInfo"]}
	case "nocodb.count_records", "nocodb.count_table_records":
		return map[string]any{"count": object["count"]}
	case "nocodb.read_record":
		return map[string]any{"row": object}
	case "nocodb.read_table_record":
		return map[string]any{"record": object}
	case "nocodb.list_table_records":
		return map[string]any{"records": nocodbList(object, "records", "list"), "pageInfo": object["pageInfo"]}
	case "nocodb.create_records", "nocodb.update_records":
		return map[string]any{"rows": nocodbList(object, "rows", "list")}
	case "nocodb.delete_records":
		return map[string]any{"deleted": true, "rows": nocodbList(object, "rows", "list")}
	case "nocodb.create_table_records", "nocodb.update_table_records", "nocodb.delete_table_records",
		"nocodb.upsert_table_records":
		return map[string]any{"records": nocodbList(object, "records", "list")}
	default:
		return object
	}
}

func nocodbList(object map[string]any, keys ...string) []any {
	for _, key := range keys {
		if items, ok := object[key].([]any); ok {
			return items
		}
	}

	return []any{}
}

func nocodbCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
		case string:
			if typed != "" {
				out[key] = typed
			}
		case map[string]any:
			if len(typed) > 0 {
				out[key] = typed
			}
		default:
			out[key] = value
		}
	}

	return out
}

func nocodbBaseTable(input map[string]any) (string, string, error) {
	baseID, err := providers.ProviderInputString(input, "baseId")
	if err != nil {
		return "", "", err
	}
	tableID, err := providers.ProviderInputString(input, "tableId")
	if err != nil {
		return "", "", err
	}

	return baseID, tableID, nil
}

func nocodbRecordID(input map[string]any, name string) (string, error) {
	if id, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
		return strconv.Itoa(id), nil
	}
	if text := providers.ProviderOptionalString(input, name); text != "" {
		return text, nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
}

func nocodbQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch typed := input[name].(type) {
		case string:
			if typed != "" {
				query.Set(name, typed)
			}
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		case float64:
			query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(name, strconv.Itoa(typed))
		}
	}
}

func nocodbValidateBaseURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return nocodbDefaultBaseURL, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The NocoDB Connection baseUrl must be an https instance root URL.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The NocoDB Connection baseUrl must be a public host.")
	}

	return strings.TrimRight(parsed.String(), "/"), nil
}
