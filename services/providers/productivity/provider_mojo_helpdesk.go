package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mojoHelpdeskAPIBaseURL = "https://app.mojohelpdesk.com/api/v2"

type mojoHelpdeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMojoHelpdeskExecutor() *mojoHelpdeskExecutor {
	return &mojoHelpdeskExecutor{client: http.DefaultClient, baseURL: mojoHelpdeskAPIBaseURL}
}

var mojoHelpdeskQueryFields = map[string][]string{
	"mojo_helpdesk.list_tickets":       {"sort_by", "sort_order", "page", "per_page"},
	"mojo_helpdesk.search_tickets":     {"query", "sf", "r", "page", "per_page"},
	"mojo_helpdesk.list_comments":      {"page", "per_page"},
	"mojo_helpdesk.list_ticket_queues": {"page", "per_page"},
	"mojo_helpdesk.list_tags":          {"sort_by", "sort_order"},
}

var mojoHelpdeskInputQueryKeys = map[string]string{
	"sort_by":    "sortBy",
	"sort_order": "sortOrder",
	"page":       "page",
	"per_page":   "perPage",
	"query":      "query",
	"sf":         "sortField",
}

func (e *mojoHelpdeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mojo Helpdesk", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	method, path, body, err := mojoHelpdeskBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, key := range mojoHelpdeskQueryFields[req.ActionID] {
		inputKey := key
		if mapped, ok := mojoHelpdeskInputQueryKeys[key]; ok {
			inputKey = mapped
		}
		if value := mojoHelpdeskQueryValue(req.Input[inputKey]); value != "" {
			query.Set(key, value)
		}
	}
	if req.ActionID == "mojo_helpdesk.search_tickets" {
		if value, present := req.Input["reverse"]; present && value != nil {
			reverse, ok := value.(bool)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "reverse must be a boolean.")
			}
			if reverse {
				query.Set("r", "1")
			} else {
				query.Set("r", "0")
			}
		}
	}

	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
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
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mojoHelpdeskErrorMessage(payload)), secret)
	}

	return payload, nil
}

func mojoHelpdeskBuildRequest(action string, input map[string]any) (string, string, map[string]any, error) {
	switch action {
	case "mojo_helpdesk.list_tickets":
		return http.MethodGet, "/tickets", nil, nil
	case "mojo_helpdesk.search_tickets":
		return http.MethodGet, "/tickets/search", nil, nil
	case "mojo_helpdesk.list_ticket_queues":
		return http.MethodGet, "/ticket_queues", nil, nil
	case "mojo_helpdesk.list_tags":
		return http.MethodGet, "/tags", nil, nil
	case "mojo_helpdesk.get_ticket", "mojo_helpdesk.update_ticket", "mojo_helpdesk.list_comments", "mojo_helpdesk.create_comment":
		id, err := mojoHelpdeskPositiveID(input["ticketId"], "ticketId")
		if err != nil {
			return "", "", nil, err
		}
		switch action {
		case "mojo_helpdesk.get_ticket":
			return http.MethodGet, "/tickets/" + strconv.Itoa(id), nil, nil
		case "mojo_helpdesk.update_ticket":
			body, err := mojoHelpdeskTicketBody(input)
			return http.MethodPut, "/tickets/" + strconv.Itoa(id), body, err
		case "mojo_helpdesk.list_comments":
			return http.MethodGet, "/tickets/" + strconv.Itoa(id) + "/comments", nil, nil
		default:
			if _, err := providers.ProviderInputString(input, "body"); err != nil {
				return "", "", nil, err
			}
			body := map[string]any{"body": input["body"]}
			for inputKey, field := range map[string]string{"timeSpent": "time_spent", "cc": "cc", "userId": "user_id"} {
				if value, ok := input[inputKey]; ok && value != nil {
					body[field] = value
				}
			}
			return http.MethodPost, "/tickets/" + strconv.Itoa(id) + "/comments", body, nil
		}
	case "mojo_helpdesk.create_ticket":
		if _, err := providers.ProviderInputString(input, "title"); err != nil {
			return "", "", nil, err
		}
		_, queuePresent, err := providers.ProviderOptionalInt(input, "ticketQueueId")
		if err != nil || !queuePresent {
			return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "ticketQueueId must be an integer.")
		}
		body, err := mojoHelpdeskTicketBody(input)
		return http.MethodPost, "/tickets", body, err
	default:
		return "", "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func mojoHelpdeskTicketBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	strings := map[string]string{
		"title": "title", "description": "description", "cc": "cc",
		"assetTag": "asset_tag", "dueOn": "due_on", "scheduledOn": "scheduled_on",
	}
	for inputKey, field := range strings {
		if value, ok := input[inputKey].(string); ok && value != "" {
			body[field] = value
		}
	}
	integers := map[string]string{
		"ticketQueueId": "ticket_queue_id", "priorityId": "priority_id", "statusId": "status_id",
		"ticketTypeId": "ticket_type_id", "assignedToId": "assigned_to_id", "ticketFormId": "ticket_form_id",
		"userId": "user_id", "assetId": "asset_id", "resolutionId": "resolution_id",
	}
	for inputKey, field := range integers {
		value, present, err := providers.ProviderOptionalInt(input, inputKey)
		if err != nil {
			return nil, err
		}
		if present {
			body[field] = value
		}
	}
	if email, ok := input["userEmail"].(string); ok && email != "" {
		body["user"] = map[string]any{"email": email}
	}
	if fields, ok := input["customFields"].(map[string]any); ok {
		for key, value := range fields {
			body["custom_field_"+key] = value
		}
	}

	return body, nil
}

func mojoHelpdeskPositiveID(value any, field string) (int, error) {
	switch typed := value.(type) {
	case int:
		if typed <= 0 {
			break
		}
		return typed, nil
	case float64:
		if typed != float64(int(typed)) || typed <= 0 {
			break
		}
		return int(typed), nil
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
}

func mojoHelpdeskQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func mojoHelpdeskErrorMessage(payload any) string {
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}
