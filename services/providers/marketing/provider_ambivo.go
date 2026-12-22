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

const (
	ambivoBaseURL          = "https://fapi.ambivo.com"
	ambivoMaxResponseBytes = 10 * 1024 * 1024
)

// ambivoExecutor implements the Ambivo CRM actions.
type ambivoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmbivoExecutor() *ambivoExecutor {
	return &ambivoExecutor{client: http.DefaultClient, baseURL: ambivoBaseURL}
}

type ambivoRequest struct {
	path   string
	method string
	query  url.Values
	body   map[string]any
}

func (e *ambivoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "ambivo.list_leads", "ambivo.create_lead", "ambivo.update_lead",
		"ambivo.list_contacts", "ambivo.create_contact", "ambivo.update_contact",
		"ambivo.list_tasks", "ambivo.create_task", "ambivo.update_task", "ambivo.delete_task":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ambivo", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "ambivo.list_leads":
		return e.listPaginatedRecords(ctx, auth, secret, req.Input, "/crm/leads", "leads")
	case "ambivo.create_lead":
		return e.writeRecord(ctx, auth, secret, req.Input, "/crm/leads", http.MethodPost, true)
	case "ambivo.update_lead":
		leadID, err := ambivoRequiredInput(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		return e.writeRecord(ctx, auth, secret, req.Input, "/crm/leads/"+url.PathEscape(leadID), http.MethodPatch, false)
	case "ambivo.list_contacts":
		return e.listContactRecords(ctx, auth, secret, req.Input)
	case "ambivo.create_contact":
		return e.writeRecord(ctx, auth, secret, req.Input, "/crm/contacts", http.MethodPost, true)
	case "ambivo.update_contact":
		contactID, err := ambivoRequiredInput(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		return e.writeRecord(ctx, auth, secret, req.Input, "/crm/contacts/"+url.PathEscape(contactID), http.MethodPatch, false)
	case "ambivo.list_tasks":
		return e.listPaginatedRecords(ctx, auth, secret, req.Input, "/crm/tasks", "tasks")
	case "ambivo.create_task":
		return e.writeRecord(ctx, auth, secret, req.Input, "/crm/tasks", http.MethodPost, true)
	case "ambivo.update_task":
		taskID, err := ambivoRequiredInput(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		return e.writeRecord(ctx, auth, secret, req.Input, "/crm/tasks/"+url.PathEscape(taskID), http.MethodPatch, false)
	default: // ambivo.delete_task
		return e.deleteTask(ctx, auth, secret, req.Input)
	}
}

func (e *ambivoExecutor) listPaginatedRecords(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	input map[string]any,
	path string,
	outputField string,
) (any, error) {
	query, err := ambivoListQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, ambivoRequest{path: path, query: query})
	if err != nil {
		return nil, err
	}
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid %s payload.", outputField)
	}
	records, err := ambivoObjectArray(body[outputField], outputField)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		outputField: records,
		"pageSize":  ambivoNullableInteger(body["page_size"]),
		"pageNum":   ambivoNullableInteger(body["page_num"]),
		"raw":       body,
	}, nil
}

func (e *ambivoExecutor) listContactRecords(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	input map[string]any,
) (any, error) {
	query, err := ambivoListQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, ambivoRequest{path: "/crm/contacts", query: query})
	if err != nil {
		return nil, err
	}

	if items, ok := payload.([]any); ok {
		contacts, err := ambivoObjectArray(items, "contacts")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contacts": contacts, "raw": items}, nil
	}
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid contacts payload.")
	}
	contacts, err := ambivoObjectArray(body["contacts"], "contacts")
	if err != nil {
		return nil, err
	}

	return map[string]any{"contacts": contacts, "raw": body}, nil
}

func (e *ambivoExecutor) writeRecord(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	input map[string]any,
	path string,
	method string,
	requireName bool,
) (any, error) {
	body, err := ambivoRecordBody(input, path == "/crm/tasks" || strings.HasPrefix(path, "/crm/tasks/"), requireName)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, ambivoRequest{path: path, method: method, body: body})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid CRM record payload.")
	}

	return map[string]any{"record": record, "raw": record}, nil
}

func (e *ambivoExecutor) deleteTask(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	input map[string]any,
) (any, error) {
	taskID, err := ambivoRequiredInput(input, "taskId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, ambivoRequest{
		path:   "/crm/tasks/" + url.PathEscape(taskID),
		method: http.MethodDelete,
	})
	if err != nil {
		return nil, err
	}
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid delete-task payload.")
	}
	deleted, ok := body["deleted"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid deleted.")
	}
	ids, err := ambivoStringArray(body["ids"], "ids")
	if err != nil {
		return nil, err
	}

	return map[string]any{"deleted": deleted, "ids": ids, "raw": body}, nil
}

func (e *ambivoExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	options ambivoRequest,
) (any, error) {
	endpoint := strings.TrimRight(e.baseURL, "/") + options.path
	if len(options.query) > 0 {
		endpoint += "?" + options.query.Encode()
	}
	method := options.method
	if method == "" {
		method = http.MethodGet
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           method,
		URL:              endpoint,
		Body:             options.body,
		Headers:          map[string]string{auth.HeaderName: ambivoAuthorizationHeader(secret)},
		MaxResponseBytes: ambivoMaxResponseBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := ambivoPayload(raw, status)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(ambivoStatusError(status, payload), secret)
	}

	return payload, nil
}

func ambivoAuthorizationHeader(apiKey string) string {
	trimmed := strings.TrimSpace(apiKey)
	if strings.HasPrefix(strings.ToLower(trimmed), "bearer ") {
		return trimmed
	}

	return "Bearer " + trimmed
}

func ambivoListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if value, ok := input["matchFilter"]; ok && value != nil {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "matchFilter must be an object.")
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "matchFilter is not JSON serializable.")
		}
		query.Set("match_filter_dict", string(raw))
	}
	if value, ok := input["evalObjectId"].(bool); ok {
		query.Set("eval_object_id", strconv.FormatBool(value))
	}
	if value, ok := input["sort"]; ok && value != nil {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sort must be an object.")
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sort is not JSON serializable.")
		}
		query.Set("sort_dict", string(raw))
	}
	if size, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		if size < 1 || size > 500 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 500.")
		}
		query.Set("page_size", strconv.Itoa(size))
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "pageNum"); err != nil {
		return nil, err
	} else if ok {
		if page < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageNum must be a positive integer.")
		}
		query.Set("page_num", strconv.Itoa(page))
	}
	for _, field := range []struct{ input, query string }{
		{"startDate", "start_date"},
		{"endDate", "end_date"},
	} {
		if text, ok := input[field.input].(string); ok {
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				query.Set(field.query, trimmed)
			}
		}
	}

	return query, nil
}

func ambivoRecordBody(input map[string]any, task bool, requireName bool) (map[string]any, error) {
	if task {
		return ambivoTaskBody(input, requireName)
	}

	return ambivoPersonBody(input, requireName)
}

func ambivoPersonBody(input map[string]any, requireName bool) (map[string]any, error) {
	body := map[string]any{}
	if requireName {
		if _, ok := input["name"]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
	}
	if value, ok := input["name"]; ok {
		name, err := ambivoRequiredTrimmed(value, "name")
		if err != nil {
			return nil, err
		}
		body["name"] = name
	}
	for _, field := range []struct{ input, body string }{
		{"email", "email"},
		{"phone", "phone"},
		{"source", "source"},
		{"status", "status"},
		{"comments", "comments"},
		{"tags", "tags"},
		{"employerName", "employer_name"},
		{"profession", "profession"},
		{"title", "title"},
		{"ssn", "ssn"},
		{"website", "website"},
		{"birthYear", "birth_year"},
		{"birthMonth", "birth_month"},
		{"birthDay", "birth_day"},
		{"decisionDate", "decision_date"},
		{"businessNeedDescription", "business_need_description"},
		{"socialProfiles", "social_dict_list"},
	} {
		if value, ok := input[field.input]; ok {
			body[field.body] = value
		}
	}

	return body, nil
}

func ambivoTaskBody(input map[string]any, requireName bool) (map[string]any, error) {
	body := map[string]any{}
	if requireName {
		if _, ok := input["name"]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
	}
	if value, ok := input["name"]; ok {
		name, err := ambivoRequiredTrimmed(value, "name")
		if err != nil {
			return nil, err
		}
		body["name"] = name
	}
	for _, field := range []struct{ input, body string }{
		{"description", "description"},
		{"status", "status"},
		{"priority", "priority"},
		{"dueDate", "due_date"},
		{"subjectType", "subject_type"},
		{"subject", "subject"},
		{"userId", "userid"},
		{"action", "action"},
		{"actionData", "action_data"},
		{"tags", "tags"},
		{"isCompleted", "is_completed"},
		{"completedDate", "completed_date"},
	} {
		if value, ok := input[field.input]; ok {
			body[field.body] = value
		}
	}

	return body, nil
}

func ambivoRequiredInput(input map[string]any, name string) (string, error) {
	return ambivoRequiredTrimmed(input[name], name)
}

func ambivoRequiredTrimmed(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}

	return strings.TrimSpace(text), nil
}

func ambivoPayload(raw []byte, status int) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned malformed JSON.")
		}
		return map[string]any{"message": strings.TrimSpace(string(raw))}, nil
	}

	return value, nil
}

func ambivoStatusError(status int, payload any) error {
	message := ambivoErrorMessage(payload)
	if message == "" {
		message = "Ambivo request failed with status " + strconv.Itoa(status)
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden,
		http.StatusTooManyRequests,
		http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func ambivoErrorMessage(payload any) string {
	body, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if detail, ok := body["detail"]; ok {
		switch value := detail.(type) {
		case string:
			if value != "" {
				return value
			}
		case []any:
			if len(value) > 0 {
				switch first := value[0].(type) {
				case string:
					if first != "" {
						return first
					}
				case map[string]any:
					if message, ok := first["msg"].(string); ok && message != "" {
						return message
					}
				}
			}
		}
	}
	switch value := body["error"].(type) {
	case string:
		if value != "" {
			return value
		}
	case map[string]any:
		if message, ok := value["message"].(string); ok && message != "" {
			return message
		}
	}
	if message, ok := body["message"].(string); ok && message != "" {
		return message
	}

	return ""
}

func ambivoNullableInteger(value any) any {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return nil
	}

	return int(number)
}

func ambivoStringArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid %s.", field)
	}
	for _, item := range items {
		if _, ok := item.(string); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid %s.", field)
		}
	}

	return items, nil
}

func ambivoObjectArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid %s.", field)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ambivo returned an invalid %s item.", field)
		}
	}

	return items, nil
}

// ambivoProxy forwards caller requests to the Ambivo API with the stored token.
type ambivoProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAmbivoProxy() *ambivoProxy {
	return &ambivoProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{"Authorization": ambivoAuthorizationHeader(apiKey)}
		},
	}}
}

func (p *ambivoProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Ambivo", true)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": ambivoBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Ambivo Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
