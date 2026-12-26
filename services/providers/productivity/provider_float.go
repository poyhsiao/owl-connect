package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const floatBaseURL = "https://api.float.com/v3"

type floatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFloatExecutor() *floatExecutor {
	return &floatExecutor{client: http.DefaultClient, baseURL: floatBaseURL}
}

func (e *floatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Float", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "float.list_accounts", "float.list_clients", "float.list_people", "float.list_projects", "float.list_allocations":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var path, key string
	query := url.Values{}
	if err := floatCommonQuery(query, req.Input); err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "float.list_accounts":
		path, key = "/accounts", "accounts"
		if value := providers.ProviderOptionalString(req.Input, "expand"); value != "" {
			if value != "people_id" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "expand must be people_id.")
			}
			query.Set("expand", value)
		}
	case "float.list_clients":
		path, key = "/clients", "clients"
	case "float.list_people":
		path, key = "/people", "people"
		floatQueryField(query, req.Input, "active", "departmentId", "peopleTypeId", "employeeType")
		floatQueryString(query, req.Input, "email", "tagName", "sort", "modifiedSince", "expand")
		if value := providers.ProviderOptionalString(req.Input, "expand"); value != "" && value != "accounts" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "expand must be accounts.")
		}
		floatQueryFields(query, req.Input)
	case "float.list_projects":
		path, key = "/projects", "projects"
		floatQueryField(query, req.Input, "active", "clientId")
		floatQueryString(query, req.Input, "tagName", "sort", "modifiedSince")
		floatQueryFields(query, req.Input)
	case "float.list_allocations":
		path, key = "/tasks", "allocations"
		floatQueryField(query, req.Input, "clientId", "projectId", "phaseId", "projectTaskId", "peopleId", "billable", "status")
		floatQueryString(query, req.Input, "startDate", "endDate", "tagName", "modifiedSince", "expand")
		if value := providers.ProviderOptionalString(req.Input, "expand"); value != "" && value != "task_days" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "expand must be task_days.")
		}
		floatQueryFields(query, req.Input)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            target,
		Headers:        map[string]string{"Authorization": auth.HeaderValue},
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := floatErrorMessage(payload)
		if message == "" {
			message = "Float request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	list, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Float returned an invalid payload.")
	}
	objects := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			objects = append(objects, object)
		}
	}

	items := make([]any, 0, len(objects))
	for _, object := range objects {
		items = append(items, floatNormalize(key, object))
	}

	return map[string]any{
		"pagination": map[string]any{
			"totalCount":  floatHeaderInt(responseHeader, "x-pagination-total-count"),
			"pageCount":   floatHeaderInt(responseHeader, "x-pagination-page-count"),
			"currentPage": floatHeaderInt(responseHeader, "x-pagination-current-page"),
			"perPage":     floatHeaderInt(responseHeader, "x-pagination-per-page"),
		},
		key: items,
	}, nil
}

func floatCommonQuery(query url.Values, input map[string]any) error {
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil || (ok && value < 1) {
		return contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil || (ok && (value < 1 || value > 200)) {
		return contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 200.")
	}
	for _, pair := range [][2]string{{"page", "page"}, {"perPage", "per-page"}} {
		if value := input[pair[0]]; value != nil {
			query.Set(pair[1], fmt.Sprint(value))
		}
	}

	return nil
}

func floatQueryField(query url.Values, input map[string]any, fields ...string) {
	aliases := map[string]string{
		"active": "active", "departmentId": "department_id", "peopleTypeId": "people_type_id",
		"employeeType": "employee_type", "clientId": "client_id", "projectId": "project_id",
		"phaseId": "phase_id", "projectTaskId": "task_meta_id", "peopleId": "people_id",
		"billable": "billable", "status": "status",
	}
	for _, field := range fields {
		if value := input[field]; value != nil {
			query.Set(aliases[field], fmt.Sprint(value))
		}
	}
}

func floatQueryString(query url.Values, input map[string]any, fields ...string) {
	aliases := map[string]string{
		"startDate": "start_date", "endDate": "end_date", "tagName": "tag_name",
		"modifiedSince": "modified_since", "expand": "expand",
	}
	for _, field := range fields {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			query.Set(aliases[field], value)
		}
	}
}

func floatQueryFields(query url.Values, input map[string]any) {
	if list, ok := input["fields"].([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			if text, ok := item.(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			query.Set("fields", strings.Join(parts, ","))
		}
	}
}

func floatHeaderInt(headers http.Header, name string) any {
	value := headers.Get(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return nil
	}

	return parsed
}

func floatNormalize(key string, record map[string]any) map[string]any {
	intOrNil := func(name string) any {
		if value, ok := record[name].(float64); ok {
			return int(value)
		}
		if text, ok := record[name].(string); ok {
			if parsed, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
				return parsed
			}
		}

		return nil
	}
	strOrNil := func(name string) any {
		if value, ok := record[name].(string); ok && value != "" {
			return value
		}

		return nil
	}
	numberOrNil := func(name string) any {
		if value, ok := record[name].(float64); ok {
			return value
		}
		if text, ok := record[name].(string); ok {
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64); err == nil {
				return parsed
			}
		}

		return nil
	}

	out := map[string]any{"raw": record}
	switch key {
	case "accounts":
		for field, target := range map[string]string{"account_id": "accountId", "account_type": "accountType", "access": "access", "active": "active", "people_id": "peopleId"} {
			out[target] = intOrNil(field)
		}
		out["name"], out["email"] = strOrNil("name"), strOrNil("email")
	case "people":
		department, _ := record["department"].(map[string]any)
		out["peopleId"], out["active"] = intOrNil("people_id"), intOrNil("active")
		out["name"], out["email"], out["jobTitle"] = strOrNil("name"), strOrNil("email"), strOrNil("job_title")
		if department != nil {
			out["departmentName"] = strOrNilIn(department, "name")
		} else {
			out["departmentName"] = nil
		}
		out["startDate"], out["endDate"] = strOrNil("start_date"), strOrNil("end_date")
	case "clients":
		out["clientId"], out["name"] = intOrNil("client_id"), strOrNil("name")
	case "projects":
		out["projectId"], out["clientId"], out["status"], out["active"] = intOrNil("project_id"), intOrNil("client_id"), intOrNil("status"), intOrNil("active")
		out["name"], out["projectCode"], out["startDate"], out["endDate"] = strOrNil("name"), strOrNil("project_code"), strOrNil("start_date"), strOrNil("end_date")
	case "allocations":
		out["taskId"], out["projectId"], out["peopleId"], out["status"], out["billable"] = intOrNil("task_id"), intOrNil("project_id"), intOrNil("people_id"), intOrNil("status"), intOrNil("billable")
		out["startDate"], out["endDate"] = strOrNil("start_date"), strOrNil("end_date")
		out["hours"] = numberOrNil("hours")
		name := strOrNil("name")
		if name == nil {
			name = strOrNil("note")
		}
		if name == nil {
			name = strOrNil("task_name")
		}
		out["name"] = name
	}

	return out
}

func strOrNilIn(object map[string]any, key string) any {
	if value, ok := object[key].(string); ok && value != "" {
		return value
	}

	return nil
}

func floatErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := object[key].(string); ok && text != "" {
			return text
		}
	}
	if list, ok := object["errors"].([]any); ok {
		for _, item := range list {
			if text, ok := item.(string); ok && text != "" {
				return text
			}
		}
	}

	return ""
}
