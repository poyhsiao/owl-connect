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

var n8nActionNames = map[string]bool{
	"n8n.activate_workflow":        true,
	"n8n.archive_workflow":         true,
	"n8n.create_data_table":        true,
	"n8n.create_data_table_column": true,
	"n8n.create_tag":               true,
	"n8n.create_variable":          true,
	"n8n.deactivate_workflow":      true,
	"n8n.delete_data_table":        true,
	"n8n.delete_data_table_column": true,
	"n8n.delete_tag":               true,
	"n8n.delete_variable":          true,
	"n8n.get_data_table":           true,
	"n8n.get_execution":            true,
	"n8n.get_execution_tags":       true,
	"n8n.get_insights_summary":     true,
	"n8n.get_workflow":             true,
	"n8n.get_workflow_tags":        true,
	"n8n.insert_data_table_rows":   true,
	"n8n.list_data_table_columns":  true,
	"n8n.list_data_table_rows":     true,
	"n8n.list_data_tables":         true,
	"n8n.list_executions":          true,
	"n8n.list_tags":                true,
	"n8n.list_variables":           true,
	"n8n.list_workflows":           true,
	"n8n.retry_execution":          true,
	"n8n.stop_execution":           true,
	"n8n.unarchive_workflow":       true,
	"n8n.update_data_table":        true,
	"n8n.update_data_table_column": true,
	"n8n.update_data_table_rows":   true,
	"n8n.update_execution_tags":    true,
	"n8n.update_tag":               true,
	"n8n.update_variable":          true,
	"n8n.update_workflow_tags":     true,
	"n8n.upsert_data_table_row":    true,
}

type n8nExecutor struct {
	client             *http.Client
	baseURLForInstance func(instanceURL string) (string, error)
}

func NewN8nExecutor() *n8nExecutor {
	return &n8nExecutor{
		client:             http.DefaultClient,
		baseURLForInstance: n8nNormalizeApiBaseURL,
	}
}

func (e *n8nExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !n8nActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, instanceURL, err := n8nParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL, err := e.baseURLForInstance(instanceURL)
	if err != nil {
		return nil, err
	}
	call, err := n8nRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	target := baseURL + call.path
	if len(call.query) > 0 {
		target += "?" + call.query.Encode()
	}
	request := providers.ProviderCall{
		Method:  call.method,
		URL:     target,
		Headers: map[string]string{"x-n8n-api-key": apiKey},
	}
	if call.body != nil {
		request.Body = call.body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, request)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := n8nErrorMessage(payload, raw, status)
		var failure error
		switch {
		case status == http.StatusTooManyRequests:
			failure = providers.ProviderStatusError(status, message)
		case status == http.StatusBadRequest || status == http.StatusConflict ||
			(status == http.StatusNotFound && call.notFoundAsInvalidInput):
			failure = contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			failure = providers.ProviderStatusError(status, message)
		}
		return nil, providers.ProviderRedactError(failure, apiKey)
	}
	if call.wrapTags {
		return map[string]any{"tags": payload}, nil
	}
	if call.fallback != nil {
		if record, ok := payload.(map[string]any); ok {
			return record, nil
		}
		return call.fallback(), nil
	}
	return payload, nil
}

func n8nParseCredential(credentials string) (apiKey, instanceURL string, err error) {
	var credential struct {
		APIKey      string `json:"apiKey"`
		InstanceURL string `json:"instanceUrl"`
	}
	if strings.TrimSpace(credentials) == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The n8n Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The n8n Connection credential must be JSON with apiKey and instanceUrl.")
	}
	apiKey = strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The n8n Connection credential needs an apiKey.")
	}
	instanceURL = strings.TrimSpace(credential.InstanceURL)
	if instanceURL == "" {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "n8n connection is missing instanceUrl.")
	}
	return apiKey, instanceURL, nil
}

func n8nNormalizeApiBaseURL(instanceURL string) (string, error) {
	raw := strings.TrimSpace(instanceURL)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "instanceUrl must be a valid URL without credentials.")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && providers.AllowPrivateNetwork()) {
		return "", contract.Errorf(contract.ErrInvalidInput, "instanceUrl must use https")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "instanceUrl must point to a public host.")
	}
	parsed.Fragment, parsed.RawQuery = "", ""
	path := strings.TrimRight(parsed.Path, "/")
	switch {
	case path == "/api/v1":
		path = ""
	case strings.HasSuffix(path, "/api/v1"):
		path = strings.TrimRight(strings.TrimSuffix(path, "/api/v1"), "/")
	}
	return parsed.Scheme + "://" + parsed.Host + path + "/api/v1", nil
}

type n8nRequestSpecResult struct {
	method                 string
	path                   string
	query                  url.Values
	body                   any
	notFoundAsInvalidInput bool
	wrapTags               bool
	fallback               func() any
}

func n8nRequestSpec(action string, input map[string]any) (n8nRequestSpecResult, error) {
	spec := n8nRequestSpecResult{method: http.MethodGet, query: url.Values{}}
	path := func(parts ...string) string {
		encoded := make([]string, 0, len(parts))
		for _, part := range parts {
			encoded = append(encoded, providers.JSEncode(part))
		}
		return "/" + strings.Join(encoded, "/")
	}
	required := func(key string) (string, error) {
		return providers.ProviderInputString(input, key)
	}
	numberID := func(key string) (string, error) {
		n, ok, err := providers.ProviderOptionalInt(input, key)
		if err != nil || !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
		}
		return strconv.Itoa(n), nil
	}
	bodyKeys := func(keys ...string) map[string]any {
		body := map[string]any{}
		for _, key := range keys {
			if value, present := input[key]; present {
				body[key] = value
			}
		}
		return body
	}

	switch action {
	case "n8n.list_workflows":
		spec.path = "/workflows"
		n8nAddBool(spec.query, input, "active")
		if tags, ok := input["tags"].([]any); ok {
			values := []string{}
			for _, item := range tags {
				if text, ok := item.(string); ok {
					values = append(values, text)
				}
			}
			if len(values) > 0 {
				spec.query.Set("tags", strings.Join(values, ","))
			}
		}
		for _, key := range []string{"name", "projectId", "cursor"} {
			n8nAddString(spec.query, input, key, key)
		}
		n8nAddBool(spec.query, input, "excludePinnedData")
		return n8nAddPagination(spec, input)

	case "n8n.get_workflow":
		id, err := required("workflowId")
		if err != nil {
			return spec, err
		}
		spec.path, spec.notFoundAsInvalidInput = path("workflows", id), true
		n8nAddBool(spec.query, input, "excludePinnedData")
		return spec, nil

	case "n8n.activate_workflow":
		id, err := required("workflowId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput = http.MethodPost, path("workflows", id, "activate"), true
		body := bodyKeys("versionId", "name", "description")
		if len(body) > 0 {
			spec.body = body
		}
		return spec, nil

	case "n8n.deactivate_workflow", "n8n.archive_workflow", "n8n.unarchive_workflow":
		id, err := required("workflowId")
		if err != nil {
			return spec, err
		}
		var cmd string
		switch action {
		case "n8n.deactivate_workflow":
			cmd = "deactivate"
		case "n8n.archive_workflow":
			cmd = "archive"
		case "n8n.unarchive_workflow":
			cmd = "unarchive"
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput = http.MethodPost, path("workflows", id, cmd), true
		return spec, nil

	case "n8n.list_executions":
		spec.path = "/executions"
		n8nAddBool(spec.query, input, "includeData")
		n8nAddBool(spec.query, input, "redactExecutionData")
		for _, key := range []string{"status", "workflowId", "projectId"} {
			n8nAddString(spec.query, input, key, key)
		}
		return n8nAddPagination(spec, input)

	case "n8n.get_execution":
		id, err := numberID("executionId")
		if err != nil {
			return spec, err
		}
		spec.path, spec.notFoundAsInvalidInput = path("executions", id), true
		n8nAddBool(spec.query, input, "includeData")
		n8nAddBool(spec.query, input, "redactExecutionData")
		return spec, nil

	case "n8n.retry_execution":
		id, err := numberID("executionId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput = http.MethodPost, path("executions", id, "retry"), true
		if _, present := input["loadWorkflow"]; present {
			spec.body = bodyKeys("loadWorkflow")
		}
		return spec, nil

	case "n8n.stop_execution":
		id, err := numberID("executionId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput = http.MethodPost, path("executions", id, "stop"), true
		return spec, nil

	case "n8n.list_tags":
		spec.path = "/tags"
		return n8nAddPagination(spec, input)

	case "n8n.create_tag":
		name, err := required("name")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.body = http.MethodPost, "/tags", map[string]any{"name": name}
		return spec, nil

	case "n8n.update_tag":
		id, err := required("tagId")
		if err != nil {
			return spec, err
		}
		name, err := required("name")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.body, spec.notFoundAsInvalidInput = http.MethodPut, path("tags", id), map[string]any{"name": name}, true
		return spec, nil

	case "n8n.delete_tag":
		id, err := required("tagId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput = http.MethodDelete, path("tags", id), true
		return spec, nil

	case "n8n.get_workflow_tags":
		id, err := required("workflowId")
		if err != nil {
			return spec, err
		}
		spec.path, spec.wrapTags, spec.notFoundAsInvalidInput = path("workflows", id, "tags"), true, true
		return spec, nil

	case "n8n.update_workflow_tags":
		id, err := required("workflowId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.body, spec.wrapTags, spec.notFoundAsInvalidInput =
			http.MethodPut, path("workflows", id, "tags"), n8nTagIDsBody(input["tagIds"]), true, true
		return spec, nil

	case "n8n.get_execution_tags":
		id, err := numberID("executionId")
		if err != nil {
			return spec, err
		}
		spec.path, spec.wrapTags, spec.notFoundAsInvalidInput = path("executions", id, "tags"), true, true
		return spec, nil

	case "n8n.update_execution_tags":
		id, err := numberID("executionId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.body, spec.wrapTags, spec.notFoundAsInvalidInput =
			http.MethodPut, path("executions", id, "tags"), n8nTagIDsBody(input["tagIds"]), true, true
		return spec, nil

	case "n8n.list_variables":
		spec.path = "/variables"
		for _, key := range []string{"projectId", "state"} {
			n8nAddString(spec.query, input, key, key)
		}
		return n8nAddPagination(spec, input)

	case "n8n.create_variable":
		key, err := required("key")
		if err != nil {
			return spec, err
		}
		value, err := required("value")
		if err != nil {
			return spec, err
		}
		body := map[string]any{"key": key, "value": value}
		if projectID := providers.ProviderOptionalString(input, "projectId"); projectID != "" {
			body["projectId"] = projectID
		}
		spec.method, spec.path, spec.body = http.MethodPost, "/variables", body
		spec.fallback = func() any { return body }
		return spec, nil

	case "n8n.update_variable":
		id, err := required("variableId")
		if err != nil {
			return spec, err
		}
		key, err := required("key")
		if err != nil {
			return spec, err
		}
		value, err := required("value")
		if err != nil {
			return spec, err
		}
		body := map[string]any{"key": key, "value": value}
		spec.method, spec.path, spec.body, spec.notFoundAsInvalidInput = http.MethodPut, path("variables", id), body, true
		spec.fallback = func() any { return map[string]any{"id": id, "key": key, "value": value} }
		return spec, nil

	case "n8n.delete_variable":
		id, err := required("variableId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput = http.MethodDelete, path("variables", id), true
		spec.fallback = func() any { return map[string]any{"id": id} }
		return spec, nil

	case "n8n.list_data_tables":
		spec.path = "/data-tables"
		n8nAddJSONObjectQuery(spec.query, "filter", input["filter"])
		n8nAddString(spec.query, input, "sortBy", "sortBy")
		return n8nAddPagination(spec, input)

	case "n8n.create_data_table":
		name, err := required("name")
		if err != nil {
			return spec, err
		}
		columns, ok := input["columns"].([]any)
		if !ok {
			return spec, contract.Errorf(contract.ErrInvalidInput, "columns must be an array.")
		}
		body := map[string]any{"name": name, "columns": columns}
		if projectID := providers.ProviderOptionalString(input, "projectId"); projectID != "" {
			body["projectId"] = projectID
		}
		spec.method, spec.path, spec.body = http.MethodPost, "/data-tables", body
		return spec, nil

	case "n8n.get_data_table":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		spec.path, spec.notFoundAsInvalidInput = path("data-tables", id), true
		return spec, nil

	case "n8n.update_data_table":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		name, err := required("name")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.body, spec.notFoundAsInvalidInput =
			http.MethodPatch, path("data-tables", id), map[string]any{"name": name}, true
		return spec, nil

	case "n8n.delete_data_table":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput = http.MethodDelete, path("data-tables", id), true
		spec.fallback = func() any { return map[string]any{"id": id} }
		return spec, nil

	case "n8n.list_data_table_columns":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		spec.path, spec.notFoundAsInvalidInput = path("data-tables", id, "columns"), true
		return spec, nil

	case "n8n.create_data_table_column":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		name, err := required("name")
		if err != nil {
			return spec, err
		}
		columnType, err := required("type")
		if err != nil {
			return spec, err
		}
		body := map[string]any{"name": name, "type": columnType}
		if index, ok, err := providers.ProviderOptionalInt(input, "index"); err != nil {
			return spec, err
		} else if ok {
			body["index"] = index
		}
		spec.method, spec.path, spec.body, spec.notFoundAsInvalidInput =
			http.MethodPost, path("data-tables", id, "columns"), body, true
		return spec, nil

	case "n8n.update_data_table_column":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		columnID, err := required("columnId")
		if err != nil {
			return spec, err
		}
		body := bodyKeys("name", "index")
		if n, ok, err := providers.ProviderOptionalInt(input, "index"); err != nil {
			return spec, err
		} else if ok {
			body["index"] = n
		}
		spec.method, spec.path, spec.body, spec.notFoundAsInvalidInput =
			http.MethodPatch, path("data-tables", id, "columns", columnID), body, true
		return spec, nil

	case "n8n.delete_data_table_column":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		columnID, err := required("columnId")
		if err != nil {
			return spec, err
		}
		spec.method, spec.path, spec.notFoundAsInvalidInput =
			http.MethodDelete, path("data-tables", id, "columns", columnID), true
		spec.fallback = func() any { return map[string]any{"id": columnID} }
		return spec, nil

	case "n8n.list_data_table_rows":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		spec.path, spec.notFoundAsInvalidInput = path("data-tables", id, "rows"), true
		n8nAddJSONObjectQuery(spec.query, "filter", input["filter"])
		n8nAddString(spec.query, input, "sortBy", "sortBy")
		n8nAddString(spec.query, input, "search", "search")
		return n8nAddPagination(spec, input)

	case "n8n.insert_data_table_rows":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		rows, ok := input["data"].([]any)
		if !ok {
			return spec, contract.Errorf(contract.ErrInvalidInput, "data must be an array.")
		}
		body := map[string]any{"data": rows}
		if returnType := providers.ProviderOptionalString(input, "returnType"); returnType != "" {
			body["returnType"] = returnType
		}
		spec.method, spec.path, spec.body, spec.notFoundAsInvalidInput =
			http.MethodPost, path("data-tables", id, "rows"), body, true
		return spec, nil

	case "n8n.update_data_table_rows", "n8n.upsert_data_table_row":
		id, err := required("dataTableId")
		if err != nil {
			return spec, err
		}
		if _, ok := input["filter"]; !ok {
			return spec, contract.Errorf(contract.ErrInvalidInput, "filter is required.")
		}
		if _, ok := input["data"]; !ok {
			return spec, contract.Errorf(contract.ErrInvalidInput, "data is required.")
		}
		body := bodyKeys("filter", "data", "returnData", "dryRun")
		spec.path = path("data-tables", id, "rows", "update")
		spec.method = http.MethodPatch
		if action == "n8n.upsert_data_table_row" {
			spec.path, spec.method = path("data-tables", id, "rows", "upsert"), http.MethodPost
		}
		spec.body, spec.notFoundAsInvalidInput = body, true
		return spec, nil

	case "n8n.get_insights_summary":
		spec.path = "/insights/summary"
		for _, field := range []struct{ input, query string }{
			{"startDate", "startDate"}, {"endDate", "endDate"}, {"projectId", "projectId"},
		} {
			n8nAddString(spec.query, input, field.input, field.query)
		}
		return spec, nil
	}
	return spec, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func n8nAddPagination(spec n8nRequestSpecResult, input map[string]any) (n8nRequestSpecResult, error) {
	if n, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return spec, err
	} else if ok {
		spec.query.Set("limit", strconv.Itoa(n))
	}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		spec.query.Set("cursor", cursor)
	}
	return spec, nil
}

func n8nAddString(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value := providers.ProviderOptionalString(input, inputKey); value != "" {
		query.Set(queryKey, value)
	}
}

func n8nAddBool(query url.Values, input map[string]any, key string) {
	if value, ok := input[key].(bool); ok {
		query.Set(key, strconv.FormatBool(value))
	}
}

func n8nAddJSONObjectQuery(query url.Values, key string, value any) {
	record, ok := value.(map[string]any)
	if !ok {
		return
	}
	raw, err := json.Marshal(record)
	if err == nil {
		query.Set(key, string(raw))
	}
}

func n8nTagIDsBody(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	tags := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if id, ok := item.(string); ok {
			tags = append(tags, map[string]any{"id": id})
		}
	}
	return tags
}

func n8nErrorMessage(payload any, raw []byte, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
				return value
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}
	return "n8n request failed with status " + strconv.Itoa(status)
}
