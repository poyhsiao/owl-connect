package productivity

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const arofloBaseURL = "https://api.aroflo.com/v2"

// arofloExecutor implements the AroFlo client, task, user and health actions.
type arofloExecutor struct {
	client  *http.Client
	baseURL string
}

func NewArofloExecutor() *arofloExecutor {
	return &arofloExecutor{client: http.DefaultClient, baseURL: arofloBaseURL}
}

func (e *arofloExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AroFlo", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "aroflo.get_health_status":
		object, err := e.request(ctx, auth, secret, "/healthcheck", nil)
		if err != nil {
			return nil, err
		}
		output := map[string]any{"status": "unknown", "raw": object}
		if status, ok := arofloOptionalString(object["status"]); ok {
			output["status"] = status
		}
		if uptime, ok := arofloOptionalInteger(object["uptime"]); ok {
			output["uptime"] = uptime
		}

		return output, nil
	case "aroflo.list_clients":
		object, err := e.request(ctx, auth, secret, "/clients", arofloQuery(req.Input, "name"))
		if err != nil {
			return nil, err
		}

		return arofloCollection(object, arofloClientSummary)
	case "aroflo.get_client":
		clientID, err := arofloEncodedInput(req.Input, "clientId")
		if err != nil {
			return nil, err
		}
		object, err := e.request(ctx, auth, secret, "/clients/"+clientID, arofloQuery(req.Input))
		if err != nil {
			return nil, err
		}

		return arofloClientDetail(object)
	case "aroflo.list_tasks":
		object, err := e.request(ctx, auth, secret, "/tasks", arofloQuery(req.Input, arofloTaskQueryFields...))
		if err != nil {
			return nil, err
		}

		return arofloCollection(object, arofloTaskSummary)
	case "aroflo.get_task":
		taskID, err := arofloEncodedInput(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		object, err := e.request(ctx, auth, secret, "/tasks/"+taskID, arofloQuery(req.Input))
		if err != nil {
			return nil, err
		}

		return arofloTaskDetail(object)
	case "aroflo.list_users":
		if _, err := providers.ProviderInputString(req.Input, "orgId"); err != nil {
			return nil, err
		}
		object, err := e.request(ctx, auth, secret, "/users", arofloQuery(req.Input,
			"orgId", "givenName", "surname", "billingPortalAccess", "assignedUsersOnly",
			"excludeDisabledStockholders", "includeArchived"))
		if err != nil {
			return nil, err
		}

		return arofloCollection(object, arofloUserSummary)
	case "aroflo.get_user":
		userID, err := arofloEncodedInput(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		object, err := e.request(ctx, auth, secret, "/users/"+userID, arofloQuery(req.Input))
		if err != nil {
			return nil, err
		}

		return arofloUserDetail(object)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

var arofloTaskQueryFields = []string{
	"businessUnitId", "status", "assignedFilterUserId", "scheduledFilterUserId", "contractorId",
	"locationId", "noLocation", "projectId", "clientId", "assetId", "serviceId", "ownerFilterOrgId",
	"subStatusList", "templateId", "tagIds", "startRow", "userBuAccessType", "assignedFilter",
	"serviceList", "statusList", "priorityList", "clientList", "requiredByFrom", "requiredByTo",
	"sortBy", "ascending", "page", "limit",
}

func (e *arofloExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := arofloPayload(raw)
	if status < 200 || status >= 300 {
		return nil, arofloStatusError(status, arofloErrorMessage(payload), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AroFlo returned an invalid response object")
	}

	return object, nil
}

func arofloPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func arofloStatusError(status int, message, secret string) error {
	if strings.TrimSpace(message) == "" {
		message = "AroFlo request failed with HTTP " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func arofloErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"error", "errorcode", "message"} {
		if text, ok := arofloOptionalString(record[field]); ok {
			return text
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if text, ok := arofloOptionalString(nested["message"]); ok {
			return text
		}
	}

	return ""
}

func arofloQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	set := func(name string, value any) {
		if value == nil {
			return
		}
		if text, ok := value.(string); ok && text == "" {
			return
		}
		if items, ok := value.([]any); ok {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, arofloQueryValue(item))
			}
			query.Set(name, strings.Join(parts, ","))

			return
		}
		query.Set(name, arofloQueryValue(value))
	}
	set("_fields", input["fields"])
	for _, key := range keys {
		set(key, input[key])
	}

	return query
}

func arofloEncodedInput(input map[string]any, field string) (string, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}

	return url.PathEscape(strings.TrimSpace(value)), nil
}

func arofloCollection(object map[string]any, normalize func(map[string]any) (map[string]any, error)) (map[string]any, error) {
	items := []any{}
	if raw, ok := object["items"].([]any); ok {
		for _, item := range raw {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AroFlo returned invalid item")
			}
			normalized, err := normalize(record)
			if err != nil {
				return nil, err
			}
			items = append(items, normalized)
		}
	}
	output := map[string]any{"items": items, "raw": object}
	if count, ok := arofloOptionalInteger(object["count"]); ok {
		output["count"] = count
	}
	if page, ok := object["page"].(map[string]any); ok {
		pageOutput := map[string]any{}
		for _, field := range []string{"count", "number", "size"} {
			if value, ok := arofloOptionalInteger(page[field]); ok {
				pageOutput[field] = value
			}
		}
		output["page"] = pageOutput
	}

	return output, nil
}

func arofloClientSummary(value map[string]any) (map[string]any, error) {
	id, err := arofloResponseString(value["id"], "client.id")
	if err != nil {
		return nil, err
	}
	output := map[string]any{"id": id, "name": "", "raw": value}
	if name, ok := arofloOptionalString(value["name"]); ok {
		output["name"] = name
	}
	if individual, ok := value["individual"].(bool); ok {
		output["individual"] = individual
	}
	if links, ok := value["_links"].(map[string]any); ok {
		output["links"] = links
	}

	return output, nil
}

func arofloClientDetail(value map[string]any) (map[string]any, error) {
	output, err := arofloClientSummary(value)
	if err != nil {
		return nil, err
	}
	arofloSetNullableString(output, "shortName", value)
	arofloSetNullableString(output, "website", value)

	return output, nil
}

func arofloTaskSummary(value map[string]any) (map[string]any, error) {
	id, err := arofloResponseString(value["id"], "task.id")
	if err != nil {
		return nil, err
	}
	output := map[string]any{"id": id, "raw": value}
	if name, ok := arofloOptionalString(value["name"]); ok {
		output["name"] = name
	}
	if status, ok := arofloOptionalString(value["status"]); ok {
		output["status"] = status
	}
	arofloSetNullableInteger(output, "jobNumber", value)
	arofloSetNullableString(output, "dueDate", value)
	for _, field := range []string{"client", "location"} {
		if record, ok := value[field].(map[string]any); ok {
			output[field] = record
		}
	}
	if links, ok := value["_links"].(map[string]any); ok {
		output["links"] = links
	}

	return output, nil
}

func arofloTaskDetail(value map[string]any) (map[string]any, error) {
	output, err := arofloTaskSummary(value)
	if err != nil {
		return nil, err
	}
	arofloSetNullableString(output, "description", value)

	return output, nil
}

func arofloUserSummary(value map[string]any) (map[string]any, error) {
	id, err := arofloResponseString(value["id"], "user.id")
	if err != nil {
		return nil, err
	}
	output := map[string]any{"id": id, "raw": value}
	for _, field := range []string{"givenName", "familyName", "accessType"} {
		if text, ok := arofloOptionalString(value[field]); ok {
			output[field] = text
		}
	}
	arofloSetNullableString(output, "email", value)
	if archived, ok := value["isArchived"].(bool); ok {
		output["isArchived"] = archived
	}
	if businessUnit, ok := value["businessUnit"].(map[string]any); ok {
		output["businessUnit"] = businessUnit
	}
	if links, ok := value["_links"].(map[string]any); ok {
		output["links"] = links
	}

	return output, nil
}

func arofloUserDetail(value map[string]any) (map[string]any, error) {
	output, err := arofloUserSummary(value)
	if err != nil {
		return nil, err
	}
	for _, field := range []string{"mobile", "phone", "position"} {
		arofloSetNullableString(output, field, value)
	}

	return output, nil
}

func arofloSetNullableString(output map[string]any, field string, value map[string]any) {
	raw, present := value[field]
	if !present {
		return
	}
	if raw == nil {
		output[field] = nil

		return
	}
	if text, ok := arofloOptionalString(raw); ok {
		output[field] = text
	}
}

func arofloSetNullableInteger(output map[string]any, field string, value map[string]any) {
	raw, present := value[field]
	if !present {
		return
	}
	if raw == nil {
		output[field] = nil

		return
	}
	if number, ok := arofloOptionalInteger(raw); ok {
		output[field] = number
	}
}

func arofloResponseString(value any, field string) (string, error) {
	text, ok := arofloOptionalString(value)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s is required.", field)
	}

	return text, nil
}

// arofloOptionalString mirrors the reference cast: only a non-blank string counts.
func arofloOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", false
	}

	return trimmed, true
}

func arofloOptionalInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && typed == math.Trunc(typed) {
			return int(typed), true
		}
	case int:
		return typed, true
	}

	return 0, false
}

func arofloQueryValue(value any) string {
	if number, ok := value.(int); ok {
		return strconv.Itoa(number)
	}

	return providers.ProviderStringValue(value)
}
