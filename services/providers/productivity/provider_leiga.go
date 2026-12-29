package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const leigaAPIBaseURL = "https://app.leiga.com/openapi/api"

type leigaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLeigaExecutor() *leigaExecutor {
	return &leigaExecutor{client: http.DefaultClient, baseURL: leigaAPIBaseURL}
}

func (e *leigaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "leiga.list_projects", "leiga.get_project", "leiga.get_project_by_key",
		"leiga.list_issues", "leiga.get_issue_by_number", "leiga.get_issue_schema":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Leiga", providers.APIKeyHeader("accessToken", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "leiga.list_projects":
		query := url.Values{}
		leigaQueryNumber(query, req.Input, "id", "id")
		leigaQueryNumber(query, req.Input, "archived", "archived")
		for _, field := range []string{"pname", "pkey"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/project/list", query, nil)
		if err != nil {
			return nil, err
		}
		projects := leigaObjectList(payload["data"])
		return map[string]any{"projects": projects, "total": len(projects), "raw": payload}, nil
	case "leiga.get_project":
		id, err := leigaRequiredNumberString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/project/info", url.Values{"projectId": {id}}, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": leigaNormalizeProject(payload["data"])}, nil
	case "leiga.get_project_by_key":
		key, err := providers.ProviderInputString(req.Input, "projectKey")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/project/info-by-key", url.Values{"projectKey": {key}}, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": leigaNormalizeProject(payload["data"])}, nil
	case "leiga.list_issues":
		projectID, err := leigaRequiredInteger(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		pageNumber, err := leigaRequiredInteger(req.Input, "pageNumber")
		if err != nil {
			return nil, err
		}
		pageSize, err := leigaRequiredInteger(req.Input, "pageSize")
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"projectId": projectID, "pageNumber": pageNumber, "pageSize": pageSize,
		}
		for _, field := range []string{"summary", "orderBy", "sort"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				body[field] = value
			}
		}
		if value, ok := req.Input["statusTypes"]; ok {
			items, err := leigaIntegerList(value, "statusTypes")
			if err != nil {
				return nil, err
			}
			body["statusTypes"] = items
		}
		if value, ok := req.Input["showedCustomFieldCodes"]; ok {
			items, err := leigaStringList(value, "showedCustomFieldCodes")
			if err != nil {
				return nil, err
			}
			body["showedCustomFieldCodes"] = items
		}
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/issue/page", nil, body)
		if err != nil {
			return nil, err
		}
		data, ok := payload["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Leiga issue list data must be an object.")
		}
		return map[string]any{
			"total": data["total"], "issues": leigaNormalizeIssues(data["list"]), "raw": payload,
		}, nil
	case "leiga.get_issue_by_number":
		issueNo, err := providers.ProviderInputString(req.Input, "issueNo")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/issue/detail-by-no", url.Values{"issueNo": {issueNo}}, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"issue": leigaNormalizeIssue(payload["data"])}, nil
	case "leiga.get_issue_schema":
		id, err := leigaRequiredNumberString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/issue/schema", url.Values{"projectId": {id}}, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"schema": leigaNormalizeSchema(payload["data"])}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *leigaExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONObject(raw, "Leiga response")
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = map[string]any{"message": strings.TrimSpace(string(raw))}
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Leiga response must be a JSON object.")
		}
	}
	message := leigaErrorMessage(payload)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if code := providers.ProviderStringValue(payload["code"]); code != "" && code != "0" {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, providers.ProviderRedactKey(message, secret)), secret)
	}
	return payload, nil
}

func leigaErrorMessage(payload map[string]any) string {
	for _, key := range []string{"message", "msg", "error", "errorMessage"} {
		if value := providers.ProviderOptionalString(payload, key); value != "" {
			return value
		}
	}
	return ""
}

func leigaQueryNumber(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value, ok, err := providers.ProviderOptionalNumber(input, inputKey); ok && err == nil {
		query.Set(queryKey, fmt.Sprintf("%.0f", value))
	}
}

func leigaRequiredNumberString(input map[string]any, key string) (string, error) {
	value, ok, err := providers.ProviderOptionalNumber(input, key)
	if !ok || err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a number.", key)
	}
	return fmt.Sprintf("%.0f", value), nil
}

func leigaRequiredInteger(input map[string]any, key string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if !ok || err != nil {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
	}
	return value, nil
}

func leigaIntegerList(value any, key string) ([]int, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of integers.", key)
	}
	result := make([]int, 0, len(items))
	for _, item := range items {
		number, ok := item.(float64)
		if !ok || number != float64(int(number)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain only integers.", key)
		}
		result = append(result, int(number))
	}
	return result, nil
}

func leigaStringList(value any, key string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", key)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain only strings.", key)
		}
		result = append(result, text)
	}
	return result, nil
}

func leigaObjectList(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, leigaNormalizeProject(record))
	}
	return out
}

func leigaNormalizeProject(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return map[string]any{
		"id": leigaNullableNumber(record["id"]), "pkey": leigaNullableString(record["pkey"]),
		"pname": leigaNullableString(record["pname"]), "description": leigaNullableString(record["description"]),
		"archived": leigaNullableNumber(record["archived"]), "raw": record,
	}
}

func leigaNormalizeIssues(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, leigaNormalizeIssue(record))
		}
	}
	return out
}

func leigaNormalizeIssue(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return map[string]any{
		"id": leigaNullableNumber(record["id"]), "issueId": leigaNullableNumber(record["issueId"]),
		"issueNo": leigaNullableString(record["issueNo"]), "summary": leigaNullableString(record["summary"]),
		"description": leigaNullableString(record["description"]), "statusName": leigaNullableString(record["statusName"]),
		"projectId": leigaNullableNumber(record["projectId"]), "raw": record,
	}
}

func leigaNormalizeSchema(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	fields := leigaObjectList(record["fields"])
	return map[string]any{"fields": fields, "raw": record}
}

func leigaNullableString(value any) any {
	if value == nil {
		return nil
	}
	return providers.ProviderStringValue(value)
}

func leigaNullableNumber(value any) any {
	number, ok, err := providers.ProviderOptionalNumber(map[string]any{"v": value}, "v")
	if !ok || err != nil {
		return nil
	}
	return number
}
