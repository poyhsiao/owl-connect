package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const airbrakeBaseURL = "https://api.airbrake.io"

// airbrakeExecutor implements the Airbrake project, deploy, group and notice
// read actions.
type airbrakeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAirbrakeExecutor() *airbrakeExecutor {
	return &airbrakeExecutor{client: http.DefaultClient, baseURL: airbrakeBaseURL}
}

func (e *airbrakeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "airbrake.list_projects", "airbrake.get_project", "airbrake.list_deploys", "airbrake.get_deploy",
		"airbrake.list_groups", "airbrake.get_group", "airbrake.list_notices", "airbrake.get_notice_status":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Airbrake", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "airbrake.list_projects":
		query, err := airbrakePagination(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, "/api/v4/projects", query)
		if err != nil {
			return nil, err
		}

		return airbrakeList(payload, "projects", airbrakeProject)
	case "airbrake.get_project":
		projectID, err := airbrakeRequiredID(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, fmt.Sprintf("/api/v4/projects/%d", projectID), nil)
		if err != nil {
			return nil, err
		}
		raw, err := airbrakeObject(payload, "Airbrake project response")
		if err != nil {
			return nil, err
		}
		project, err := airbrakeWrapped(raw, "project")
		if err != nil {
			return nil, err
		}

		return map[string]any{"project": airbrakeProject(project), "raw": raw}, nil
	case "airbrake.list_deploys":
		projectID, err := airbrakeRequiredID(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		query, err := airbrakePagination(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, fmt.Sprintf("/api/v4/projects/%d/deploys", projectID), query)
		if err != nil {
			return nil, err
		}

		return airbrakeList(payload, "deploys", airbrakeDeploy)
	case "airbrake.get_deploy":
		projectID, err := airbrakeRequiredID(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		deployID, err := airbrakeRequiredID(req.Input, "deployId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, fmt.Sprintf("/api/v4/projects/%d/deploys/%d", projectID, deployID), nil)
		if err != nil {
			return nil, err
		}
		raw, err := airbrakeObject(payload, "Airbrake deploy response")
		if err != nil {
			return nil, err
		}
		deploy, err := airbrakeWrapped(raw, "deploy")
		if err != nil {
			return nil, err
		}

		return map[string]any{"deploy": airbrakeDeploy(deploy), "raw": raw}, nil
	case "airbrake.list_groups":
		projectID, err := airbrakeRequiredID(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		query, err := airbrakePagination(req.Input)
		if err != nil {
			return nil, err
		}
		for name, key := range map[string]string{"deployId": "deploy_id"} {
			value, ok, err := airbrakeOptionalID(req.Input, name)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
		for _, name := range []string{"archived", "muted"} {
			value, ok, err := airbrakeOptionalBool(req.Input, name)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(name, strconv.FormatBool(value))
			}
		}
		for name, key := range map[string]string{"startTime": "start_time", "endTime": "end_time"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
				query.Set(key, value)
			}
		}
		if order := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "order")); order != "" {
			switch order {
			case "last_notice", "notice_count", "weight", "created":
				query.Set("order", order)
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "order must be last_notice, notice_count, weight, or created.")
			}
		}
		payload, err := e.request(ctx, auth, fmt.Sprintf("/api/v4/projects/%d/groups", projectID), query)
		if err != nil {
			return nil, err
		}

		return airbrakeList(payload, "groups", airbrakeGroup)
	case "airbrake.get_group":
		projectID, err := airbrakeRequiredID(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		groupID, err := airbrakeRequiredID(req.Input, "groupId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, fmt.Sprintf("/api/v4/projects/%d/groups/%d", projectID, groupID), nil)
		if err != nil {
			return nil, err
		}
		raw, err := airbrakeObject(payload, "Airbrake group response")
		if err != nil {
			return nil, err
		}
		group, err := airbrakeWrapped(raw, "group")
		if err != nil {
			return nil, err
		}

		return map[string]any{"group": airbrakeGroup(group), "raw": raw}, nil
	case "airbrake.list_notices":
		projectID, err := airbrakeRequiredID(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		groupID, err := airbrakeRequiredID(req.Input, "groupId")
		if err != nil {
			return nil, err
		}
		query, err := airbrakePagination(req.Input)
		if err != nil {
			return nil, err
		}
		if version := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "version")); version != "" {
			query.Set("version", version)
		}
		payload, err := e.request(ctx, auth, fmt.Sprintf("/api/v4/projects/%d/groups/%d/notices", projectID, groupID), query)
		if err != nil {
			return nil, err
		}

		return airbrakeList(payload, "notices", airbrakeNotice)
	default:
		projectID, err := airbrakeRequiredID(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		noticeUUID, err := providers.ProviderInputString(req.Input, "noticeUuid")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, fmt.Sprintf("/api/v4/projects/%d/notice-status/%s", projectID, url.PathEscape(noticeUUID)), nil)
		if err != nil {
			return nil, err
		}
		raw, err := airbrakeObject(payload, "Airbrake notice status response")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"status":  airbrakeString(raw["status"]),
			"groupId": airbrakeInteger(raw["groupId"], raw["group_id"]),
			"message": airbrakeFirstString(raw, "message", "error"),
			"raw":     raw,
		}, nil
	}
}

func (e *airbrakeExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	values := url.Values{}
	for name, entries := range query {
		for _, entry := range entries {
			values.Add(name, entry)
		}
	}
	values.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path + "?" + values.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	payload := airbrakePayload(raw, status)
	if status < 200 || status >= 300 {
		message := airbrakeErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Airbrake request failed with status %d", status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.QueryValue))
	}

	return payload, nil
}

func airbrakePayload(raw []byte, status int) any {
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func airbrakeErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message := airbrakeFirstString(record, "message", "error"); message != "" {
		return message
	}
	if errorsList, ok := record["errors"].([]any); ok {
		parts := make([]string, 0, len(errorsList))
		for _, entry := range errorsList {
			parts = append(parts, fmt.Sprint(entry))
		}

		return strings.Join(parts, ", ")
	}

	return ""
}

func airbrakePagination(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"page", "limit"} {
		value, ok, err := airbrakeOptionalID(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return query, nil
}

func airbrakeRequiredID(input map[string]any, name string) (int, error) {
	value, ok, err := airbrakeOptionalID(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

func airbrakeOptionalID(input map[string]any, name string) (int, bool, error) {
	value, present := input[name]
	if !present || value == nil || value == "" {
		return 0, false, nil
	}
	parsed, ok := airbrakeIntegerValue(value)
	if !ok || parsed <= 0 {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return int(parsed), true, nil
}

func airbrakeOptionalBool(input map[string]any, name string) (bool, bool, error) {
	value, present := input[name]
	if !present || value == nil || value == "" {
		return false, false, nil
	}
	if flag, ok := value.(bool); ok {
		return flag, true, nil
	}

	return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
}

func airbrakeIntegerValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed), true
		}
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed, true
		}
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64); err == nil {
			return parsed, true
		}
	}

	return 0, false
}

func airbrakeList(payload any, collection string, normalize func(map[string]any) map[string]any) (any, error) {
	raw, err := airbrakeObject(payload, "Airbrake "+collection+" response")
	if err != nil {
		return nil, err
	}
	items := []any{}
	if entries, ok := raw[collection].([]any); ok {
		for _, entry := range entries {
			record, err := airbrakeObject(entry, "Airbrake "+collection+" item")
			if err != nil {
				return nil, err
			}
			items = append(items, normalize(record))
		}
	}

	return map[string]any{
		collection: items,
		"count":    airbrakeInteger(raw["count"]),
		"page":     airbrakeInteger(raw["page"]),
		"raw":      raw,
	}, nil
}

func airbrakeWrapped(raw map[string]any, name string) (map[string]any, error) {
	value, present := raw[name]
	if !present || value == nil {
		return raw, nil
	}

	return airbrakeObject(value, "Airbrake "+name)
}

func airbrakeObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an object.", label)
	}

	return record, nil
}

func airbrakeProject(raw map[string]any) map[string]any {
	return map[string]any{"id": airbrakeInteger(raw["id"]), "name": airbrakeString(raw["name"]), "raw": raw}
}

func airbrakeDeploy(raw map[string]any) map[string]any {
	return map[string]any{
		"id":          airbrakeInteger(raw["id"]),
		"environment": airbrakeString(raw["environment"]),
		"username":    airbrakeString(raw["username"]),
		"revision":    airbrakeString(raw["revision"]),
		"version":     airbrakeString(raw["version"]),
		"raw":         raw,
	}
}

func airbrakeGroup(raw map[string]any) map[string]any {
	return map[string]any{
		"id":           airbrakeInteger(raw["id"]),
		"errorClass":   airbrakeFirstString(raw, "errorClass", "error_class"),
		"errorMessage": airbrakeFirstString(raw, "errorMessage", "error_message", "message"),
		"noticeCount":  airbrakeInteger(raw["noticeCount"], raw["notice_count"]),
		"lastNoticeAt": airbrakeFirstString(raw, "lastNoticeAt", "last_notice_at"),
		"raw":          raw,
	}
}

func airbrakeNotice(raw map[string]any) map[string]any {
	id := airbrakeFirstString(raw, "id", "uuid")
	if id == "" {
		if integer, ok := airbrakeIntegerValue(raw["id"]); ok {
			id = strconv.FormatInt(integer, 10)
		}
	}

	return map[string]any{
		"id":        airbrakeNullableString(id),
		"message":   airbrakeNullableString(airbrakeFirstString(raw, "message", "error_message")),
		"createdAt": airbrakeNullableString(airbrakeFirstString(raw, "createdAt", "created_at")),
		"raw":       raw,
	}
}

func airbrakeFirstString(record map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := airbrakeString(record[key]); value != "" {
			return value
		}
	}

	return ""
}

func airbrakeString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func airbrakeNullableString(value string) any {
	if value == "" {
		return nil
	}

	return value
}

func airbrakeInteger(values ...any) any {
	for _, value := range values {
		if parsed, ok := airbrakeIntegerValue(value); ok {
			return parsed
		}
	}

	return nil
}

// airbrakeProxy forwards caller requests to the Airbrake API with the
// connection's User API key, reusing the bounded generic proxy.
type airbrakeProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAirbrakeProxy() *airbrakeProxy {
	return &airbrakeProxy{forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes}}
}

func (p *airbrakeProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Airbrake")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("key", apiKey)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": airbrakeBaseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Airbrake Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
