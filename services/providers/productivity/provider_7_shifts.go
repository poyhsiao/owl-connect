package productivity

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

const sevenShiftsBaseURL = "https://api.7shifts.com"

// sevenShiftsExecutor implements the 7shifts read actions.
type sevenShiftsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSevenShiftsExecutor() *sevenShiftsExecutor {
	return &sevenShiftsExecutor{client: http.DefaultClient, baseURL: sevenShiftsBaseURL}
}

func (e *sevenShiftsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "7shifts", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Authorization": auth.HeaderValue}
	companyGUID := sevenShiftsCredentialField(req.Credentials, "companyGuid")
	if value := providers.ProviderOptionalString(req.Input, "companyGuid"); value != "" {
		companyGUID = value
	}
	if companyGUID != "" {
		headers["x-company-guid"] = companyGUID
	}
	if apiVersion := providers.ProviderOptionalString(req.Input, "apiVersion"); apiVersion != "" {
		headers["x-api-version"] = apiVersion
	}

	switch req.ActionID {
	case "7_shifts.retrieve_identity":
		payload, err := e.request(ctx, "/v2/whoami", nil, headers, secret)
		if err != nil {
			return nil, err
		}
		identity, err := sevenShiftsIdentity(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"identity": identity}, nil
	case "7_shifts.list_companies":
		payload, err := e.request(ctx, "/v2/companies", sevenShiftsQuery(req.Input, "modified_since"), headers, secret)
		if err != nil {
			return nil, err
		}
		companies, err := sevenShiftsEntityArray(payload, "company")
		if err != nil {
			return nil, err
		}
		return map[string]any{"companies": companies}, nil
	case "7_shifts.get_company":
		id, err := sevenShiftsIntegerInput(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, "/v2/companies/"+strconv.Itoa(id), nil, headers, secret)
		if err != nil {
			return nil, err
		}
		company, err := sevenShiftsCompany(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"company": company}, nil
	case "7_shifts.list_locations", "7_shifts.list_departments", "7_shifts.list_roles", "7_shifts.list_users":
		return e.list(ctx, req, headers, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *sevenShiftsExecutor) list(ctx context.Context, req contract.ExecuteRequest, headers map[string]string, secret string) (any, error) {
	companyID, err := sevenShiftsIntegerInput(req.Input, "company_id")
	if err != nil {
		return nil, err
	}
	var path, kind string
	var keys []string
	switch req.ActionID {
	case "7_shifts.list_locations":
		path, kind, keys = "/v2/company/%d/locations", "location", []string{"modified_since", "deleted", "cursor", "limit"}
	case "7_shifts.list_departments":
		path, kind, keys = "/v2/company/%d/departments", "department", []string{"modified_since", "location_id", "cursor", "limit"}
	case "7_shifts.list_roles":
		path, kind, keys = "/v2/company/%d/roles", "role", []string{"location_id", "department_id", "ids", "modified_since", "cursor", "limit"}
	default:
		path, kind, keys = "/v2/company/%d/users", "user", []string{"modified_since", "location_id", "department_id", "role_id", "status", "name", "sort_by", "cursor", "limit"}
	}
	payload, err := e.request(ctx, fmt.Sprintf(path, companyID), sevenShiftsQuery(req.Input, keys...), headers, secret)
	if err != nil {
		return nil, err
	}
	entities, err := sevenShiftsEntityArray(payload, kind)
	if err != nil {
		return nil, err
	}
	cursor, err := sevenShiftsCursor(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{kind + "s": entities, "cursor": cursor}, nil
}

func (e *sevenShiftsExecutor) request(ctx context.Context, path string, query url.Values, headers map[string]string, secret string) (any, error) {
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts returned an empty response.")
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, sevenShiftsErrorMessage(payload))
	}

	return payload, nil
}

func sevenShiftsCredentialField(credentials, field string) string {
	var credential map[string]any
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ""
	}
	value, _ := credential[field].(string)

	return strings.TrimSpace(value)
}

func sevenShiftsQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		value := input[key]
		switch typed := value.(type) {
		case []any:
			parts := make([]string, 0, len(typed))
			for _, item := range typed {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			query.Set(key, strings.Join(parts, ","))
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case string:
			query.Set(key, typed)
		}
	}

	return query
}

func sevenShiftsIntegerInput(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", field)
	}

	return value, nil
}

func sevenShiftsErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "detail", "title", "error_description", "error"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func sevenShiftsIdentity(payload any) (map[string]any, error) {
	data, err := sevenShiftsDataWrapper(payload, "7shifts identity")
	if err != nil {
		return nil, err
	}
	record, ok := data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts identity payload is missing data.")
	}
	identityID, err := sevenShiftsIntegerField(record, "identity_id", "7shifts identity")
	if err != nil {
		return nil, err
	}
	users := []any{}
	if items, ok := record["users"].([]any); ok {
		for _, item := range items {
			user, err := sevenShiftsIdentityUser(item)
			if err != nil {
				return nil, err
			}
			users = append(users, user)
		}
	}

	return map[string]any{"identityId": identityID, "users": users, "raw": record}, nil
}

func sevenShiftsIdentityUser(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts identity user is missing or invalid.")
	}
	id, err := sevenShiftsIntegerField(record, "id", "7shifts identity user")
	if err != nil {
		return nil, err
	}
	companyID, err := sevenShiftsIntegerField(record, "company_id", "7shifts identity user")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":         id,
		"identityId": sevenShiftsNullableInteger(record["identity_id"]),
		"companyId":  companyID,
		"firstName":  sevenShiftsNullableString(record["first_name"]),
		"lastName":   sevenShiftsNullableString(record["last_name"]),
		"email":      sevenShiftsNullableString(record["email"]),
		"active":     sevenShiftsNullableBoolean(record["active"]),
		"raw":        record,
	}, nil
}

func sevenShiftsCompany(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts company is missing or invalid.")
	}

	return sevenShiftsEntity(record, "company")
}

func sevenShiftsEntityArray(payload any, kind string) ([]any, error) {
	data, err := sevenShiftsDataWrapper(payload, "7shifts "+kind+" list")
	if err != nil {
		return nil, err
	}
	items, ok := data.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts %s list is missing data.", kind)
	}
	entities := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts %s is missing or invalid.", kind)
		}
		entity, err := sevenShiftsEntity(record, kind)
		if err != nil {
			return nil, err
		}
		entities = append(entities, entity)
	}

	return entities, nil
}

func sevenShiftsEntity(record map[string]any, kind string) (map[string]any, error) {
	id, err := sevenShiftsIntegerField(record, "id", "7shifts "+kind)
	if err != nil {
		return nil, err
	}
	if kind == "user" {
		return map[string]any{
			"id":        id,
			"firstName": sevenShiftsNullableString(record["first_name"]),
			"lastName":  sevenShiftsNullableString(record["last_name"]),
			"email":     sevenShiftsNullableString(record["email"]),
			"active":    sevenShiftsNullableBoolean(record["active"]),
			"raw":       record,
		}, nil
	}
	name, ok := record["name"].(string)
	if !ok || name == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "7shifts %s name is missing.", kind)
	}
	entity := map[string]any{"id": id, "name": name, "raw": record}
	if kind == "company" {
		entity["status"] = sevenShiftsNullableString(record["status"])
	}

	return entity, nil
}

func sevenShiftsCursor(payload any) (any, error) {
	record, _ := payload.(map[string]any)
	meta, _ := record["meta"].(map[string]any)
	cursor, ok := meta["cursor"].(map[string]any)
	if !ok {
		return nil, nil
	}

	return map[string]any{
		"current": sevenShiftsNullableString(cursor["current"]),
		"prev":    sevenShiftsNullableString(cursor["prev"]),
		"next":    sevenShiftsNullableString(cursor["next"]),
		"count":   sevenShiftsNullableInteger(cursor["count"]),
	}, nil
}

func sevenShiftsDataWrapper(payload any, label string) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing or invalid.", label)
	}
	data, ok := record["data"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing data.", label)
	}

	return data, nil
}

func sevenShiftsIntegerField(record map[string]any, field, label string) (int, error) {
	if number, ok := record[field].(float64); ok && number == float64(int(number)) {
		return int(number), nil
	}
	return 0, contract.Errorf(contract.ErrProviderRequest, "%s %s is missing.", label, field)
}

func sevenShiftsNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func sevenShiftsNullableInteger(value any) any {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return nil
	}

	return number
}

func sevenShiftsNullableBoolean(value any) any {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		if typed == "true" {
			return true
		}
		if typed == "false" {
			return false
		}
	}

	return nil
}
