package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ongageDefaultBaseURL = "https://api.ongage.com"

type ongageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOngageExecutor() *ongageExecutor {
	return &ongageExecutor{client: http.DefaultClient}
}

var ongageStatuses = map[string]bool{
	"resubscribe": true, "unsubscribe": true, "bounce": true, "complaint": true, "soft_bounce": true,
}

func (e *ongageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ongage", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = ongageDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any

	switch req.ActionID {
	case "ongage.list_lists":
		path = "/api/lists"
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && limit < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil || ok && offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
		for _, pair := range [][2]string{{"name", "name"}, {"type", "type"}, {"sort", "sort"}, {"order", "order"}} {
			value := providers.ProviderOptionalString(input, pair[0])
			if value == "" {
				continue
			}
			if pair[0] == "type" && value != "sending" && value != "suppression" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "type must be sending or suppression.")
			}
			if pair[0] == "order" && value != "ASC" && value != "DESC" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "order must be ASC or DESC.")
			}
			query.Set(pair[1], value)
		}
	case "ongage.get_list":
		listID, err := ongageListID(input, true)
		if err != nil {
			return nil, err
		}
		path = "/api/lists/" + listID
	case "ongage.get_contact_by_email", "ongage.get_contact_by_id":
		listID, err := ongageListID(input, true)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "ongage.get_contact_by_email" {
			email, err := providers.ProviderInputString(input, "email")
			if err != nil {
				return nil, err
			}
			path = "/" + listID + "/api/contacts/by_email/" + providers.JSEncode(email)
		} else {
			contactID, err := providers.ProviderInputString(input, "contactId")
			if err != nil {
				return nil, err
			}
			path = "/" + listID + "/api/contacts/by_id/" + providers.JSEncode(contactID)
		}
	case "ongage.upsert_contacts", "ongage.update_contacts":
		listID, err := ongageListID(input, true)
		if err != nil {
			return nil, err
		}
		contacts, err := ongageContacts(input["contacts"])
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/"+listID+"/api/v2/contacts"
		if req.ActionID == "ongage.update_contacts" {
			method = http.MethodPut
		}
		if len(contacts) == 1 {
			body = contacts[0]
		} else {
			body = contacts
		}
	case "ongage.change_contact_status":
		listID, err := ongageListID(input, true)
		if err != nil {
			return nil, err
		}
		changeTo, err := providers.ProviderInputString(input, "changeTo")
		if err != nil {
			return nil, err
		}
		if !ongageStatuses[changeTo] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "changeTo is not a supported contact status.")
		}
		emails, ok := input["emails"].([]any)
		if !ok || len(emails) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "emails must be a non-empty array.")
		}
		cleanEmails := make([]any, 0, len(emails))
		for _, email := range emails {
			if text, ok := email.(string); ok && strings.TrimSpace(text) != "" {
				cleanEmails = append(cleanEmails, text)
			}
		}
		if len(cleanEmails) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "emails must contain non-empty strings.")
		}
		payload := map[string]any{
			"list_id":   ongageIntValue(listID),
			"change_to": changeTo,
			"emails":    cleanEmails,
		}
		for _, pair := range [][2]string{{"ocxChildId", "ocx_child_id"}, {"ocxConnectionId", "ocx_connection_id"}} {
			if value, ok, err := providers.ProviderOptionalInt(input, pair[0]); err != nil || ok && value < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", pair[0])
			} else if ok {
				payload[pair[1]] = value
			}
		}
		method, path, body = http.MethodPost, "/"+listID+"/api/v2/contacts/change_status", payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Ongage")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	metadata, _ := object["metadata"].(map[string]any)
	payload := object["payload"]
	apiError := metadata["error"] == true
	if status < http.StatusOK || status >= http.StatusMultipleChoices || apiError {
		message := ongageErrorMessage(metadata, payload)
		if message == "" {
			message = "Ongage request failed."
		}
		if apiError && status >= http.StatusOK && status < http.StatusMultipleChoices {
			status = http.StatusBadRequest
			if code, ok, _ := providers.ProviderOptionalInt(payloadObject(payload), "code"); ok && code >= 400 {
				status = code
			}
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if req.ActionID == "ongage.list_lists" {
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Ongage returned an invalid list payload."), secret)
		}
		total := len(items)
		if count, ok, _ := providers.ProviderOptionalInt(metadata, "total"); ok {
			total = count
		}
		return map[string]any{"lists": items, "total": total}, nil
	}
	result, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Ongage returned an invalid payload."), secret)
	}
	if req.ActionID == "ongage.get_list" {
		return map[string]any{"list": result}, nil
	}
	if strings.HasPrefix(req.ActionID, "ongage.get_contact_") {
		return map[string]any{"contact": result}, nil
	}
	return result, nil
}

func ongageListID(input map[string]any, required bool) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "listId")
	if err != nil || (required && (!ok || value < 1)) {
		return "", contract.Errorf(contract.ErrInvalidInput, "listId must be a positive integer.")
	}
	if !ok {
		return "", nil
	}
	return strconv.Itoa(value), nil
}

func ongageIntValue(text string) int {
	value, _ := strconv.Atoi(text)
	return value
}

func ongageContacts(value any) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "contacts must be a non-empty array.")
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contacts must contain objects.")
		}
		out = append(out, entry)
	}
	return out, nil
}

func payloadObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	if object == nil {
		return map[string]any{}
	}
	return object
}

func ongageErrorMessage(metadata map[string]any, payload any) string {
	if object := payloadObject(payload); object != nil {
		for _, key := range []string{"message", "error"} {
			if text := providers.ProviderOptionalString(object, key); text != "" {
				return text
			}
		}
		if items, ok := object["errors"].([]any); ok {
			for _, item := range items {
				if text, ok := item.(string); ok && text != "" {
					return text
				}
			}
		}
		if nested, ok := object["errors"].(map[string]any); ok {
			for _, value := range nested {
				if text, ok := value.(string); ok && text != "" {
					return text
				}
			}
		}
	}
	return providers.ProviderOptionalString(metadata, "message")
}
