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

const accredibleBaseURL = "https://api.accredible.com"

// accredibleExecutor implements the Accredible certificate actions.
type accredibleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAccredibleCertificatesExecutor() *accredibleExecutor {
	return &accredibleExecutor{client: http.DefaultClient, baseURL: accredibleBaseURL}
}

func (e *accredibleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Accredible", providers.APIKeyHeader("Authorization", "Token token="))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "accredible_certificates.list_groups":
		payload, err := e.request(ctx, http.MethodGet, "/v1/issuer/all_groups", nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		record, err := accredibleRecord(payload, "Accredible list groups response")
		if err != nil {
			return nil, err
		}
		groups, err := accredibleGroupList(record["groups"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"groups": groups, "meta": accrediblePaginationMeta(record["meta"])}, nil
	case "accredible_certificates.get_group":
		groupID, err := accredibleStringLikeInput(req.Input, "group_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodGet, "/v1/issuer/groups/"+url.PathEscape(groupID), nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		record, err := accredibleRecord(payload, "Accredible get group response")
		if err != nil {
			return nil, err
		}
		group, err := accredibleGroup(record["group"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"group": group}, nil
	case "accredible_certificates.search_groups":
		payload, err := e.request(ctx, http.MethodPost, "/v1/issuer/groups/search", nil, accredibleCompact(req.Input), auth, secret)
		if err != nil {
			return nil, err
		}
		record, err := accredibleRecord(payload, "Accredible search groups response")
		if err != nil {
			return nil, err
		}
		groups, err := accredibleGroupList(record["groups"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"groups": groups, "meta": accrediblePaginationMeta(record["meta"])}, nil
	case "accredible_certificates.list_credentials":
		query := url.Values{}
		for _, key := range []string{"group_id", "email", "recipient_id", "license_id", "start_date", "end_date", "start_updated_date", "end_updated_date", "page_size", "page"} {
			if value := req.Input[key]; value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		payload, err := e.request(ctx, http.MethodGet, "/v1/all_credentials", query, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		record, err := accredibleRecord(payload, "Accredible list credentials response")
		if err != nil {
			return nil, err
		}
		credentials, err := accredibleCredentialList(record["credentials"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"credentials": credentials, "meta": accrediblePaginationMeta(record["meta"])}, nil
	case "accredible_certificates.get_credential":
		id, err := accredibleStringLikeInput(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodGet, "/v1/credentials/"+url.PathEscape(id), nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		record, err := accredibleRecord(payload, "Accredible get credential response")
		if err != nil {
			return nil, err
		}
		credential, err := accredibleCredential(record["credential"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"credential": credential}, nil
	case "accredible_certificates.search_credentials":
		payload, err := e.request(ctx, http.MethodPost, "/v1/credentials/search", nil, accredibleCompact(req.Input), auth, secret)
		if err != nil {
			return nil, err
		}
		record, err := accredibleRecord(payload, "Accredible search credentials response")
		if err != nil {
			return nil, err
		}
		credentials, err := accredibleCredentialList(record["credentials"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"credentials": credentials, "meta": accrediblePaginationMeta(record["meta"])}, nil
	case "accredible_certificates.create_credential":
		payload, err := e.request(ctx, http.MethodPost, "/v1/credentials", nil, accredibleCompact(req.Input), auth, secret)
		if err != nil {
			return nil, err
		}
		record, err := accredibleRecord(payload, "Accredible create credential response")
		if err != nil {
			return nil, err
		}
		credential, err := accredibleCredential(record["credential"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"credential": credential}, nil
	case "accredible_certificates.delete_credential":
		id, err := accredibleStringLikeInput(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodDelete, "/v1/credentials/"+url.PathEscape(id), nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		var credential any
		if value, ok := record["credential"]; ok && value != nil {
			credential, err = accredibleCredential(value)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"deleted": true, "credential": credential}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *accredibleExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Accredible returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, accredibleErrorMessage(payload))
	}

	return payload, nil
}

func accredibleCompact(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func accredibleStringLikeInput(input map[string]any, field string) (string, error) {
	switch value := input[field].(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return value, nil
		}
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64), nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
}

func accredibleErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	switch errorValue := record["error"].(type) {
	case string:
		if strings.TrimSpace(errorValue) != "" {
			return errorValue
		}
	case map[string]any:
		if message, ok := errorValue["message"].(string); ok && message != "" {
			return message
		}
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return ""
}

func accredibleRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func accredibleGroupList(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return []any{}, nil
	}
	groups := make([]any, 0, len(items))
	for _, item := range items {
		group, err := accredibleGroup(item)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}

	return groups, nil
}

func accredibleGroup(value any) (map[string]any, error) {
	record, err := accredibleRecord(value, "Accredible group")
	if err != nil {
		return nil, err
	}
	id, ok := record["id"].(float64)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Accredible group is missing id.")
	}

	return map[string]any{
		"id":                id,
		"name":              accredibleStringOrNull(record["name"]),
		"courseName":        accredibleStringOrNull(record["course_name"]),
		"courseDescription": accredibleStringOrNull(record["course_description"]),
		"language":          accredibleStringOrNull(record["language"]),
		"designName":        accredibleStringOrNull(record["design_name"]),
		"departmentId":      accredibleNullableNumber(record["department_id"]),
		"raw":               record,
	}, nil
}

func accredibleCredentialList(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return []any{}, nil
	}
	credentials := make([]any, 0, len(items))
	for _, item := range items {
		credential, err := accredibleCredential(item)
		if err != nil {
			return nil, err
		}
		credentials = append(credentials, credential)
	}

	return credentials, nil
}

func accredibleCredential(value any) (map[string]any, error) {
	record, err := accredibleRecord(value, "Accredible credential")
	if err != nil {
		return nil, err
	}
	id, err := accredibleStringLikeResponse(record["id"], "credential.id")
	if err != nil {
		return nil, err
	}
	var recipient any
	if record["recipient"] != nil {
		recipient, err = accredibleRecipient(record["recipient"])
		if err != nil {
			return nil, err
		}
	}

	return map[string]any{
		"id":          id,
		"name":        accredibleStringOrNull(record["name"]),
		"description": accredibleStringOrNull(record["description"]),
		"complete":    accredibleNullableBoolean(record["complete"]),
		"issuedOn":    accredibleStringOrNull(record["issued_on"]),
		"expiredOn":   accredibleStringOrNull(record["expired_on"]),
		"groupId":     accredibleNullableNumber(record["group_id"]),
		"groupName":   accredibleStringOrNull(record["group_name"]),
		"url":         accredibleStringOrNull(record["url"]),
		"encodedId":   accredibleStringOrNull(record["encoded_id"]),
		"private":     accredibleNullableBoolean(record["private"]),
		"recipient":   recipient,
		"raw":         record,
	}, nil
}

func accredibleRecipient(value any) (map[string]any, error) {
	record, err := accredibleRecord(value, "Accredible recipient")
	if err != nil {
		return nil, err
	}
	var id any
	if record["id"] != nil {
		id, err = accredibleStringLikeResponse(record["id"], "id")
		if err != nil {
			return nil, err
		}
	}
	var metaData any
	if metadata, ok := record["meta_data"].(map[string]any); ok {
		metaData = metadata
	}

	return map[string]any{
		"id":       id,
		"name":     accredibleStringOrNull(record["name"]),
		"email":    accredibleStringOrNull(record["email"]),
		"metaData": metaData,
	}, nil
}

func accrediblePaginationMeta(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}

	return map[string]any{
		"currentPage": accredibleNullableNumber(record["current_page"]),
		"nextPage":    accredibleNullableNumber(record["next_page"]),
		"prevPage":    accredibleNullableNumber(record["prev_page"]),
		"totalPages":  accredibleNullableNumber(record["total_pages"]),
		"totalCount":  accredibleNullableNumber(record["total_count"]),
		"raw":         record,
	}
}

func accredibleStringLikeResponse(value any, field string) (string, error) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return typed, nil
		}
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "Accredible response missing %s.", field)
}

func accredibleStringOrNull(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func accredibleNullableNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func accredibleNullableBoolean(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}
