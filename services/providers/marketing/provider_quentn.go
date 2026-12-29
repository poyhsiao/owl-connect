package marketing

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

type quentnExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQuentnExecutor() *quentnExecutor {
	return &quentnExecutor{client: http.DefaultClient}
}

type quentnCredential struct {
	APIKey   string `json:"apiKey"`
	SystemID string `json:"systemId"`
	ServerID string `json:"serverId"`
}

type quentnRoute struct {
	method     string
	path       string
	pathKey    string
	pathSuffix string
	query      []string
	intID      bool
	body       func(input map[string]any) (any, error)
	listKey    string
}

var quentnRoutes = map[string]quentnRoute{
	"quentn.list_users":             {path: "/users", query: []string{"range", "limit", "sort"}, listKey: "users"},
	"quentn.get_user":               {path: "/user/", pathKey: "user_id", intID: true},
	"quentn.get_contact_by_id":      {path: "/contact/", pathKey: "contact_id", intID: true, query: []string{"fields"}},
	"quentn.find_contacts_by_email": {path: "/contact/", pathKey: "email", query: []string{"fields"}},
	"quentn.create_contact":         {method: http.MethodPost, path: "/contact", body: quentnCreateContactBody},
	"quentn.update_contact":         {method: http.MethodPut, path: "/contact/", pathKey: "contact_id", intID: true, body: quentnUpdateContactBody},
	"quentn.delete_contact":         {method: http.MethodDelete, path: "/contact/", pathKey: "contact_id", intID: true},
	"quentn.list_terms":             {path: "/terms", query: []string{"offset", "limit"}, listKey: "terms"},
	"quentn.get_term":               {path: "/terms/", pathKey: "term_id", intID: true},
	"quentn.create_term":            {method: http.MethodPost, path: "/terms", body: quentnCreateTermBody},
	"quentn.update_term":            {method: http.MethodPut, path: "/terms/", pathKey: "term_id", intID: true, body: quentnUpdateTermBody},
	"quentn.delete_term":            {method: http.MethodDelete, path: "/terms/", pathKey: "term_id", intID: true},
	"quentn.list_contact_terms":     {path: "/contact/", pathKey: "contact_id", intID: true, pathSuffix: "/terms", listKey: "terms"},
	"quentn.set_contact_terms":      {method: http.MethodPut, path: "/contact/", pathKey: "contact_id", intID: true, pathSuffix: "/terms", body: quentnTermIDsBody},
	"quentn.remove_contact_terms":   {method: http.MethodDelete, path: "/contact/", pathKey: "contact_id", intID: true, pathSuffix: "/terms", query: []string{"term_ids"}},
}

func (e *quentnExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := quentnRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential quentnCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quentn Connection credential needs an apiKey.")
	}
	systemID, err := quentnDNSLabel(credential.SystemID)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quentn Connection credential needs a valid systemId.")
	}
	serverID, err := quentnDNSLabel(credential.ServerID)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quentn Connection credential needs a valid serverId.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	base := e.baseURL
	if base == "" {
		base = fmt.Sprintf("https://%s.%s.quentn.com/public/api/V1", systemID, serverID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathKey != "" {
		if route.intID {
			id, err := providers.ProviderRequiredInt(input, route.pathKey)
			if err != nil || id <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", route.pathKey)
			}
			path += strconv.Itoa(id)
		} else {
			value, err := providers.ProviderInputString(input, route.pathKey)
			if err != nil {
				return nil, err
			}
			path += providers.JSEncode(value)
		}
	}
	path += route.pathSuffix
	query := url.Values{}
	for _, key := range route.query {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		if key == "fields" {
			fields, _, err := providers.ProviderOptionalStrings(input, "fields")
			if err != nil {
				return nil, err
			}
			if len(fields) > 0 {
				query.Set("fields", strings.Join(fields, ","))
			}
			continue
		}
		if key == "term_ids" {
			ids, err := quentnPositiveIntList(input, "term_ids")
			if err != nil {
				return nil, err
			}
			parts := make([]string, 0, len(ids))
			for _, id := range ids {
				parts = append(parts, strconv.Itoa(id))
			}
			query.Set("ids", strings.Join(parts, "|"))
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + apiKey, "content-type": "application/json"},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body != nil {
		body, err := route.body(input)
		if err != nil {
			return nil, err
		}
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(quentnStatusError(status, payload), apiKey)
	}
	if route.listKey != "" {
		if list, ok := payload.([]any); ok {
			return map[string]any{route.listKey: list, "raw": list}, nil
		}
		if record, ok := payload.(map[string]any); ok {
			if list, ok := record["data"].([]any); ok {
				return map[string]any{route.listKey: list, "raw": record}, nil
			}
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Quentn returned an invalid list response.")
	}
	if req.ActionID == "quentn.find_contacts_by_email" {
		if list, ok := payload.([]any); ok {
			return map[string]any{"contacts": list, "raw": list}, nil
		}
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Quentn returned an invalid response object.")
	}
	return map[string]any{"raw": record}, nil
}

func quentnDNSLabel(value string) (string, error) {
	label := strings.ToLower(strings.TrimSpace(value))
	if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return "", contract.Errorf(contract.ErrInvalidInput, "invalid DNS label")
	}
	for _, r := range label {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return "", contract.Errorf(contract.ErrInvalidInput, "invalid DNS label")
		}
	}
	return label, nil
}

func quentnPositiveIntList(input map[string]any, key string) ([]int, error) {
	list, ok := input[key].([]any)
	if !ok || len(list) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of positive integers.", key)
	}
	out := make([]int, 0, len(list))
	for _, item := range list {
		switch value := item.(type) {
		case float64:
			if value > 0 && value == float64(int(value)) {
				out = append(out, int(value))
				continue
			}
		case int:
			if value > 0 {
				out = append(out, value)
				continue
			}
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain positive integers.", key)
	}
	return out, nil
}

func quentnCreateContactBody(input map[string]any) (any, error) {
	contact, ok := input["contact"].(map[string]any)
	if !ok || len(contact) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
	}
	hasEmail, hasPhone := false, false
	for key, value := range contact {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			if key == "email" {
				hasEmail = true
			}
			if key == "phone" {
				hasPhone = true
			}
		}
	}
	if !hasEmail && !hasPhone {
		return nil, contract.Errorf(contract.ErrInvalidInput, "contact needs an email or phone.")
	}
	body := map[string]any{"contact": contact}
	for _, key := range []string{"duplicate_check_method", "duplicate_merge_method", "flood_limit", "spam_protection"} {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if fields, ok, err := providers.ProviderOptionalStrings(input, "return_fields"); err != nil {
		return nil, err
	} else if ok {
		body["return_fields"] = fields
	}
	return body, nil
}

func quentnUpdateContactBody(input map[string]any) (any, error) {
	updates, ok := input["updates"].(map[string]any)
	if !ok || len(updates) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "updates must be an object.")
	}
	body := map[string]any{}
	for key, value := range updates {
		body[key] = value
	}
	if fields, ok, err := providers.ProviderOptionalStrings(input, "return_fields"); err != nil {
		return nil, err
	} else if ok {
		body["return_fields"] = fields
	}
	return body, nil
}

func quentnCreateTermBody(input map[string]any) (any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	return providers.ProviderCompactMap(map[string]any{"name": name, "description": input["description"]}), nil
}

func quentnUpdateTermBody(input map[string]any) (any, error) {
	body := providers.ProviderCompactMap(map[string]any{"name": input["name"], "description": input["description"]})
	if len(body) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "name or description is required.")
	}
	return body, nil
}

func quentnTermIDsBody(input map[string]any) (any, error) {
	return quentnPositiveIntList(input, "term_ids")
}

func quentnStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
