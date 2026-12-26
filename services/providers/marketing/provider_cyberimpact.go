package marketing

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

const cyberimpactDefaultBaseURL = "https://api.cyberimpact.com"

type cyberimpactExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCyberimpactExecutor() *cyberimpactExecutor {
	return &cyberimpactExecutor{client: http.DefaultClient, baseURL: cyberimpactDefaultBaseURL}
}

func (e *cyberimpactExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	parts := strings.SplitN(strings.TrimPrefix(req.ActionID, "cyberimpact."), "_", 2)
	if len(parts) != 2 {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	verb, resource := parts[0], parts[1]
	var listResource string
	var singular string
	switch resource {
	case "members", "member":
		listResource, singular = "members", "member"
	case "groups", "group":
		listResource, singular = "groups", "group"
	case "templates", "template":
		listResource, singular = "templates", "template"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	method := http.MethodGet
	path := "/" + listResource
	query := url.Values{}
	idField := "id"
	if listResource == "members" {
		idField = "key"
	}
	var body map[string]any
	writeMethod := ""
	switch verb {
	case "list":
		cyberimpactListQuery(query, req.Input)
	case "get":
		id, err := cyberimpactID(req.Input, idField)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
		if format, ok := req.Input["dateReturnFormat"].(string); ok && format != "" {
			query.Set("dateReturnFormat", format)
		}
	case "create", "update", "replace":
		if verb == "update" {
			if err := cyberimpactRequireField(req.Input, listResource); err != nil {
				return nil, err
			}
			id, err := cyberimpactID(req.Input, idField)
			if err != nil {
				return nil, err
			}
			path += "/" + providers.JSEncode(id)
			writeMethod = http.MethodPatch
		} else if verb == "replace" {
			if err := cyberimpactRequireField(req.Input, listResource); err != nil {
				return nil, err
			}
			id, err := cyberimpactID(req.Input, idField)
			if err != nil {
				return nil, err
			}
			path += "/" + providers.JSEncode(id)
			writeMethod = http.MethodPut
		} else {
			if err := cyberimpactRequireCreateFields(req.Input, listResource); err != nil {
				return nil, err
			}
			writeMethod = http.MethodPost
		}
		method = writeMethod
		body = cyberimpactBody(req.Input)
	case "delete":
		id, err := cyberimpactID(req.Input, idField)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, path+"/"+providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cyberimpact", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path + cyberimpactQuerySuffix(query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cyberimpact returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(cyberimpactErrorMessage(payload, status), secret))
	}

	switch verb {
	case "list":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cyberimpact list response is invalid")
		}
		items, ok := record[listResource].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cyberimpact "+listResource+" response is invalid")
		}
		result := map[string]any{listResource: cyberimpactObjects(items), "raw": record}
		for _, key := range []string{"totalCount", "page", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(record, key); err == nil && ok {
				result[key] = float64(value)
			} else {
				result[key] = float64(len(items))
			}
		}
		if sort, ok := record["sort"].(string); ok {
			result["sort"] = sort
		} else {
			result["sort"] = ""
		}
		return result, nil
	case "delete":
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		return map[string]any{"result": record}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cyberimpact response must be an object")
		}
		return map[string]any{singular: record}, nil
	}
}

func cyberimpactID(input map[string]any, field string) (string, error) {
	switch value := input[field].(type) {
	case string:
		if strings.TrimSpace(value) == "" || value == "." || value == ".." {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty identifier.", field)
		}
		return value, nil
	case float64:
		if value == float64(int(value)) {
			return strconv.Itoa(int(value)), nil
		}
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
}

func cyberimpactListQuery(query url.Values, input map[string]any) {
	for _, field := range []string{"status", "sort", "joinedOnFrom", "joinedOnTo", "updatedOnFrom", "updatedOnTo", "dateReturnFormat"} {
		if text, ok := input[field].(string); ok && strings.TrimSpace(text) != "" {
			query.Set(field, text)
		}
	}
	for _, field := range []string{"page", "limit"} {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
			query.Set(field, strconv.Itoa(value))
		}
	}
}

func cyberimpactRequireCreateFields(input map[string]any, resource string) error {
	switch resource {
	case "members":
		if _, err := providers.ProviderInputString(input, "email"); err != nil {
			return err
		}
	case "groups":
		if _, err := providers.ProviderInputString(input, "title"); err != nil {
			return err
		}
		if _, ok := input["isPublic"].(bool); !ok {
			return contract.Errorf(contract.ErrInvalidInput, "isPublic must be a boolean.")
		}
	case "templates":
		if _, err := providers.ProviderInputString(input, "title"); err != nil {
			return err
		}
		return cyberimpactRequireField(input, resource)
	}
	return nil
}

func cyberimpactRequireField(input map[string]any, resource string) error {
	var fields []string
	switch resource {
	case "members":
		fields = []string{"email", "gender", "firstname", "lastname", "company", "language", "birthdate", "postalCode", "country", "note", "customFields"}
	case "groups":
		fields = []string{"title", "isPublic"}
	case "templates":
		if input["title"] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "title is required.")
		}
		fields = []string{"bodyHtml", "bodyText"}
	}
	for _, field := range fields {
		if input[field] != nil {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "At least one %s field is required.", resource)
}

func cyberimpactBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, field := range []string{
		"email", "gender", "firstname", "lastname", "company", "language", "birthdate",
		"postalCode", "country", "note", "customFields", "title", "bodyHtml", "bodyText",
	} {
		if value, ok := input[field]; ok && value != nil {
			body[field] = value
		}
	}
	if value, ok := input["isPublic"].(bool); ok {
		body["isPublic"] = value
	}
	if ids, ok := input["groupIds"].([]any); ok {
		values := make([]string, 0, len(ids))
		for _, item := range ids {
			values = append(values, providers.ProviderStringValue(item))
		}
		body["groups"] = strings.Join(values, ",")
	}
	return body
}

func cyberimpactQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func cyberimpactObjects(items []any) []any {
	result := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			result = append(result, record)
		} else {
			result = append(result, map[string]any{})
		}
	}
	return result
}

func cyberimpactErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "description"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return fmt.Sprintf("Cyberimpact request failed with status %d", status)
}
