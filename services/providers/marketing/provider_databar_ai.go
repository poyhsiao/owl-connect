package marketing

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

const databarAIAPIBaseURL = "https://api.databar.ai"

type databarAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDatabarAIExecutor() *databarAIExecutor {
	return &databarAIExecutor{client: http.DefaultClient, baseURL: databarAIAPIBaseURL}
}

var databarAIActionNames = map[string]bool{
	"databar_ai.get_user_info":     true,
	"databar_ai.list_tables":       true,
	"databar_ai.create_table":      true,
	"databar_ai.get_table_columns": true,
	"databar_ai.get_table_rows":    true,
	"databar_ai.insert_rows":       true,
	"databar_ai.list_enrichments":  true,
	"databar_ai.get_enrichment":    true,
	"databar_ai.run_enrichment":    true,
	"databar_ai.get_task_status":   true,
	"databar_ai.run_waterfall":     true,
}

func (e *databarAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !databarAIActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Databar.ai", providers.APIKeyHeader("x-apikey", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "databar_ai.get_user_info":
		method, path = http.MethodGet, "/v1/user/me"
	case "databar_ai.list_tables":
		method, path = http.MethodGet, "/v1/table/"
	case "databar_ai.create_table":
		method, path = http.MethodPost, "/v1/table/create"
		body = databarAIPick(req.Input, "name", "columns", "rows")
	case "databar_ai.get_table_columns":
		table, err := providers.ProviderInputString(req.Input, "table_uuid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/v1/table/"+providers.JSEncode(table)+"/columns"
	case "databar_ai.get_table_rows":
		table, err := providers.ProviderInputString(req.Input, "table_uuid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/v1/table/"+providers.JSEncode(table)+"/rows"
		query = url.Values{}
		databarAIAddQuery(query, req.Input, "per_page")
		databarAIAddQuery(query, req.Input, "page")
		if filter, ok := req.Input["filter"]; ok && filter != nil {
			raw, err := json.Marshal(filter)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filter must be JSON serializable.")
			}
			query.Set("filter", string(raw))
		}
	case "databar_ai.insert_rows":
		table, err := providers.ProviderInputString(req.Input, "table_uuid")
		if err != nil {
			return nil, err
		}
		if _, ok := req.Input["rows"]; !ok || req.Input["rows"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rows is required.")
		}
		method, path = http.MethodPost, "/v1/table/"+providers.JSEncode(table)+"/rows"
		body = databarAIPick(req.Input, "rows", "options", "return_rows")
	case "databar_ai.list_enrichments":
		method, path = http.MethodGet, "/v1/enrichments/"
		query = url.Values{}
		for _, key := range []string{"q", "page", "limit", "category"} {
			databarAIAddQuery(query, req.Input, key)
		}
		if value, ok := req.Input["authorized_only"].(bool); ok {
			query.Set("authorized_only", "true")
			if !value {
				query.Set("authorized_only", "false")
			}
		}
	case "databar_ai.get_enrichment":
		id, err := providers.ProviderInputString(req.Input, "enrichment_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/v1/enrichments/"+providers.JSEncode(id)
	case "databar_ai.run_enrichment":
		id, err := providers.ProviderInputString(req.Input, "enrichment_id")
		if err != nil {
			return nil, err
		}
		if _, ok := req.Input["params"]; !ok || req.Input["params"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "params is required.")
		}
		method, path = http.MethodPost, "/v1/enrichments/"+providers.JSEncode(id)+"/run"
		body = databarAIPick(req.Input, "params", "pagination")
	case "databar_ai.get_task_status":
		id, err := providers.ProviderInputString(req.Input, "task_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/v1/tasks/"+providers.JSEncode(id)
	case "databar_ai.run_waterfall":
		id, err := providers.ProviderInputString(req.Input, "waterfall_identifier")
		if err != nil {
			return nil, err
		}
		if _, ok := req.Input["params"]; !ok || req.Input["params"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "params is required.")
		}
		if _, ok := req.Input["enrichments"]; !ok || req.Input["enrichments"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "enrichments is required.")
		}
		method, path = http.MethodPost, "/v1/waterfalls/"+providers.JSEncode(id)+"/run"
		body = databarAIPick(req.Input, "params", "enrichments", "email_verifier")
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	call := providers.ProviderCall{Method: method, URL: e.baseURL + path, Headers: headers}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}
	if len(body) > 0 {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := databarAIMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "databar_ai.get_user_info":
		return map[string]any{"user": databarAINormalize(payload, "email", "balance", "plan", "workspace", "first_name", "raw")}, nil
	case "databar_ai.list_tables":
		items, _ := payload.([]any)
		tables := make([]any, 0, len(items))
		for _, item := range items {
			tables = append(tables, databarAINormalize(item, "identifier", "name", "created_at", "updated_at", "workspace_identifier", "table_url", "raw"))
		}
		return map[string]any{"tables": tables}, nil
	case "databar_ai.create_table":
		return map[string]any{"table": databarAINormalize(payload, "identifier", "name", "created_at", "updated_at", "workspace_identifier", "table_url", "raw")}, nil
	case "databar_ai.get_table_columns":
		items, _ := payload.([]any)
		columns := make([]any, 0, len(items))
		for _, item := range items {
			columns = append(columns, databarAINormalize(item, "identifier", "internal_name", "additional_intenal_name", "name", "type_of_value", "data_processor_id", "raw"))
		}
		return map[string]any{"columns": columns}, nil
	case "databar_ai.get_table_rows":
		return map[string]any{"rows": databarAINormalize(payload, "has_next_page", "total_count", "page", "data", "raw")}, nil
	case "databar_ai.insert_rows":
		record, _ := payload.(map[string]any)
		items, _ := record["results"].([]any)
		results := make([]any, 0, len(items))
		for _, item := range items {
			results = append(results, databarAINormalize(item, "action", "id", "index", "row_data", "raw"))
		}
		return map[string]any{"results": results}, nil
	case "databar_ai.get_enrichment":
		return map[string]any{"enrichment": databarAIObject(payload)}, nil
	case "databar_ai.run_enrichment", "databar_ai.get_task_status", "databar_ai.run_waterfall":
		return map[string]any{"task": databarAINormalize(payload, "task_id", "request_id", "status", "data", "error", "credits_spent", "raw")}, nil
	default:
		return map[string]any{"result": payload}, nil
	}
}

func databarAIPick(input map[string]any, keys ...string) map[string]any {
	result := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			result[key] = value
		}
	}

	return result
}

func databarAIAddQuery(query url.Values, input map[string]any, key string) {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		query.Set(key, value)
	} else if number, ok, err := providers.ProviderOptionalNumber(input, key); err == nil && ok {
		query.Set(key, databarAINumber(number))
	}
}

func databarAIMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	switch detail := record["detail"].(type) {
	case string:
		return detail
	case nil:
	default:
		raw, _ := json.Marshal(detail)
		return string(raw)
	}
	if message, ok := record["error"].(string); ok {
		return message
	}

	return ""
}

func databarAIObject(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

var databarAIDefaults = map[string]any{
	"balance": float64(0), "email": "", "plan": "", "identifier": "", "name": "",
	"created_at": "", "updated_at": "", "table_url": "", "internal_name": "",
	"type_of_value": "", "task_id": "", "status": "",
}

func databarAINormalize(value any, fields ...string) map[string]any {
	record := databarAIObject(value)
	out := make(map[string]any, len(fields))
	for _, field := range fields {
		if field == "raw" {
			out["raw"] = record
			continue
		}
		if val, ok := record[field]; ok && val != nil {
			out[field] = val
		} else {
			out[field] = databarAIDefaults[field]
		}
	}

	return out
}

func databarAINumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
