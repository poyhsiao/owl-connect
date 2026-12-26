package comms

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

const justcallDefaultBaseURL = "https://api.justcall.io"

// JustcallExecutor implements the JustCall v2.1 contacts and users API actions.
type JustcallExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJustcallExecutor() *JustcallExecutor {
	return &JustcallExecutor{Client: http.DefaultClient, BaseURL: justcallDefaultBaseURL}
}

func (e *JustcallExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return justcallDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JustcallExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey    string `json:"apiKey"`
		APISecret string `json:"apiSecret"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The JustCall Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The JustCall Connection credential must be JSON with an apiKey and apiSecret.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	apiSecret := strings.TrimSpace(credential.APISecret)
	if apiKey == "" || apiSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The JustCall Connection credential needs an apiKey and apiSecret.")
	}
	authorization := apiKey + ":" + apiSecret

	action := strings.TrimPrefix(req.ActionID, "justcall.")
	method, path, query, body, err := justcallRequest(action, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL() + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": authorization}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
		call.Headers["content-type"] = "application/json"
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, justcallRedact(err, apiKey, apiSecret, authorization)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, justcallRedact(err, apiKey, apiSecret, authorization)
	}
	if status < 200 || status >= 300 {
		return nil, justcallRedact(providers.ProviderStatusError(status, justcallErrorMessage(payload)), apiKey, apiSecret, authorization)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "JustCall response is not an object.")
	}
	if action == "list_contacts" || action == "list_users" {
		records := justcallListRecords(record)
		pagination := justcallPagination(record)
		return map[string]any{"records": records, "pagination": pagination, "raw": record}, nil
	}
	data, _ := record["data"].(map[string]any)
	if data == nil {
		data = record
	}
	return map[string]any{"record": data, "raw": record}, nil
}

func justcallRequest(action string, input map[string]any) (method, path string, query url.Values, body map[string]any, err error) {
	query = url.Values{}
	switch action {
	case "list_contacts":
		path = "/v2.1/contacts"
		justcallQueryBool(query, input, "acrossTeam", "across_team")
		justcallQueryArray(query, input, "agentIds", "agent_ids")
		justcallQueryArray(query, input, "statuses", "status")
		justcallQueryString(query, input, "contactNumber", "contact_number")
		justcallQueryString(query, input, "firstName", "first_name")
		justcallQueryString(query, input, "lastName", "last_name")
		justcallQueryString(query, input, "order", "order")
		for _, pair := range [][2]string{{"perPage", "per_page"}, {"page", "page"}, {"lastContactIdFetched", "last_contact_id_fetched"}} {
			if value, ok := input[pair[0]]; ok && value != nil {
				query.Set(pair[1], justcallStringValue(value))
			}
		}
	case "get_contact", "get_user":
		id, idErr := justcallIdentifier(input)
		if idErr != nil {
			return "", "", nil, nil, idErr
		}
		resource := "contacts"
		if action == "get_user" {
			resource = "users"
		}
		path = "/v2.1/" + resource + "/" + id
	case "create_contact":
		method, path = http.MethodPost, "/v2.1/contacts"
		if _, err := providers.ProviderInputString(input, "firstName"); err != nil {
			return "", "", nil, nil, err
		}
		if _, err := providers.ProviderInputString(input, "contactNumber"); err != nil {
			return "", "", nil, nil, err
		}
		body = justcallContactBody(input)
	case "update_contact":
		if err := justcallAssertSelector(input); err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodPut, "/v2.1/contacts"
		body = justcallContactBody(input)
		body["id"] = input["id"]
		if input["notes"] != nil {
			body["notes"] = input["notes"]
		}
	case "update_contact_status":
		if err := justcallAssertSelector(input); err != nil {
			return "", "", nil, nil, err
		}
		if _, ok := input["addTo"]; !ok {
			if _, ok := input["removeFrom"]; !ok {
				return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "addTo or removeFrom is required.")
			}
		}
		method, path = http.MethodPut, "/v2.1/contacts/status"
		body = map[string]any{}
		for from, to := range map[string]string{
			"id": "id", "contactNumber": "contact_number", "addTo": "add_to",
			"removeFrom": "remove_from", "acrossTeam": "across_team",
		} {
			if value, ok := input[from]; ok && value != nil {
				body[to] = value
			}
		}
	case "delete_contact":
		if err := justcallAssertSelector(input); err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodDelete, "/v2.1/contacts"
		if input["id"] != nil {
			query.Set("id", justcallStringValue(input["id"]))
		}
		justcallQueryString(query, input, "contactNumber", "contact_number")
		justcallQueryBool(query, input, "acrossTeam", "across_team")
	case "list_users":
		path = "/v2.1/users"
		justcallQueryBool(query, input, "available", "available")
		justcallQueryString(query, input, "email", "email")
		justcallQueryString(query, input, "role", "role")
		justcallQueryString(query, input, "order", "order")
		for _, pair := range [][2]string{{"groupId", "group_id"}, {"page", "page"}, {"perPage", "per_page"}} {
			if value, ok := input[pair[0]]; ok && value != nil {
				query.Set(pair[1], justcallStringValue(value))
			}
		}
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	return method, path, query, body, nil
}

func justcallAssertSelector(input map[string]any) error {
	if input["id"] == nil && input["contactNumber"] == nil {
		return contract.Errorf(contract.ErrInvalidInput, "id or contactNumber is required.")
	}
	return nil
}

func justcallIdentifier(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil {
		return "", err
	}
	if !ok || id < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
	}
	return strconv.Itoa(id), nil
}

func justcallContactBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for from, to := range map[string]string{
		"firstName": "first_name", "lastName": "last_name", "contactNumber": "contact_number",
		"otherNumbers": "other_numbers", "extension": "extension", "email": "email",
		"company": "company", "address": "address", "notes": "notes", "acrossTeam": "across_team",
		"agentId": "agent_id", "agentIds": "agent_ids",
	} {
		if value, ok := input[from]; ok && value != nil {
			body[to] = value
		}
	}
	return body
}

func justcallQueryString(query url.Values, input map[string]any, from, to string) {
	if value := providers.ProviderOptionalString(input, from); value != "" {
		query.Set(to, value)
	}
}

func justcallQueryBool(query url.Values, input map[string]any, from, to string) {
	if value, ok := input[from].(bool); ok {
		query.Set(to, strconv.FormatBool(value))
	}
}

func justcallQueryArray(query url.Values, input map[string]any, from, to string) {
	if items, ok := input[from].([]any); ok {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			parts = append(parts, justcallStringValue(item))
		}
		query.Set(to, strings.Join(parts, ","))
	}
}

func justcallListRecords(payload map[string]any) []any {
	if data, ok := payload["data"].(map[string]any); ok {
		if items, ok := data["data"].([]any); ok {
			return items
		}
	}
	if items, ok := payload["data"].([]any); ok {
		return items
	}
	if items, ok := payload["records"].([]any); ok {
		return items
	}
	return []any{}
}

func justcallPagination(payload map[string]any) map[string]any {
	for _, key := range []string{"pagination", "meta"} {
		if record, ok := payload[key].(map[string]any); ok {
			return record
		}
	}
	if data, ok := payload["data"].(map[string]any); ok {
		if record, ok := data["pagination"].(map[string]any); ok {
			return record
		}
	}
	return map[string]any{}
}

func justcallErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error"} {
		switch value := record[key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return value
			}
		case map[string]any:
			if text, ok := value["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return ""
}

func justcallRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}
	return err
}

func justcallStringValue(value any) string {
	switch typed := value.(type) {
	case int:
		return strconv.Itoa(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}
