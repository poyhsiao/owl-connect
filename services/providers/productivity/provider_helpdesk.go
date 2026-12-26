package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const helpdeskAPIBaseURL = "https://api.helpdesk.com"

type helpdeskCredential struct {
	AccountID string `json:"accountId"`
}

type helpdeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHelpdeskExecutor() *helpdeskExecutor {
	return &helpdeskExecutor{client: http.DefaultClient, baseURL: helpdeskAPIBaseURL}
}

func (e *helpdeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "HelpDesk")
	if err != nil {
		return nil, err
	}
	var credential helpdeskCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.AccountID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The HelpDesk Connection credential needs an accountId.")
	}
	authValue := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.AccountID+":"+secret))

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "helpdesk.list_tickets":
		path = "/v1/tickets"
		if req.Input["next"] != nil && req.Input["prev"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "list_tickets accepts either next or prev, not both.")
		}
		helpdeskTicketQuery(query, req.Input)
	case "helpdesk.get_ticket":
		id, err := providers.ProviderInputString(req.Input, "ticketId")
		if err != nil {
			return nil, err
		}
		path = "/v1/tickets/" + providers.JSEncode(id)
	case "helpdesk.create_ticket":
		method, path = http.MethodPost, "/v1/tickets"
		ticketBody, err := helpdeskTicketBody(req.Input)
		if err != nil {
			return nil, err
		}
		body = ticketBody
	case "helpdesk.update_ticket":
		id, err := providers.ProviderInputString(req.Input, "ticketId")
		if err != nil {
			return nil, err
		}
		update := map[string]any{}
		for key, value := range req.Input {
			if key != "ticketId" {
				update[key] = value
			}
		}
		if len(update) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_ticket requires at least one field to update.")
		}
		ticketBody, err := helpdeskTicketBody(update)
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPatch, "/v1/tickets/"+providers.JSEncode(id), ticketBody
	case "helpdesk.delete_ticket":
		id, err := providers.ProviderInputString(req.Input, "ticketId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/tickets/"+providers.JSEncode(id)
	case "helpdesk.move_ticket_to_silo":
		id, err := providers.ProviderInputString(req.Input, "ticketId")
		if err != nil {
			return nil, err
		}
		silo, err := providers.ProviderInputString(req.Input, "silo")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPut, "/v1/tickets/"+providers.JSEncode(id)+"/silo", map[string]any{"silo": silo}
	case "helpdesk.list_agents":
		path = "/v1/agents"
	case "helpdesk.list_teams":
		path = "/v1/teams"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": authValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers, ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(helpdeskErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		if (req.ActionID == "helpdesk.delete_ticket" || req.ActionID == "helpdesk.move_ticket_to_silo") &&
			strings.TrimSpace(string(raw)) == "OK" {
			return map[string]any{"ok": true}, nil
		}
		return nil, parseErr
	}

	switch req.ActionID {
	case "helpdesk.list_tickets":
		items, _ := payload.([]any)
		if items == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HelpDesk tickets response must be an array.")
		}
		sortBy := providers.ProviderOptionalString(req.Input, "sortBy")
		if sortBy == "" {
			sortBy = "createdAt"
		}
		return map[string]any{
			"tickets":      items,
			"totalPages":   helpdeskHeaderInt(responseHeaders, "x-total-pages"),
			"totalResults": helpdeskHeaderInt(responseHeaders, "x-total-results"),
			"nextCursor":   helpdeskCursor(items, sortBy, len(items)-1),
			"prevCursor":   helpdeskCursor(items, sortBy, 0),
		}, nil
	case "helpdesk.get_ticket", "helpdesk.create_ticket", "helpdesk.update_ticket":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HelpDesk ticket response must be an object.")
		}
		return map[string]any{"ticket": record}, nil
	case "helpdesk.delete_ticket", "helpdesk.move_ticket_to_silo":
		text, ok := payload.(string)
		if !ok || strings.TrimSpace(text) != "OK" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HelpDesk acknowledgement response must be OK.")
		}
		return map[string]any{"ok": true}, nil
	case "helpdesk.list_agents":
		items, _ := payload.([]any)
		return map[string]any{"agents": items}, nil
	case "helpdesk.list_teams":
		items, _ := payload.([]any)
		return map[string]any{"teams": items}, nil
	default:
		return payload, nil
	}
}

func helpdeskTicketQuery(query url.Values, input map[string]any) {
	for _, key := range []string{
		"status", "silo", "spam", "subject", "query", "shortId", "priority",
		"createdDateFrom", "createdDateTo", "updatedDateFrom", "updatedDateTo", "pageSize", "order", "sortBy",
	} {
		helpdeskSetQuery(query, key, input[key])
	}
	if ids := helpdeskList(input["teamIds"]); len(ids) > 0 {
		query.Set("teamIDs[]", strings.Join(ids, ","))
	}
	if ids := helpdeskList(input["tagIds"]); len(ids) > 0 {
		query.Set("tagIDs[]", strings.Join(ids, ","))
	}
	if flag, ok := input["hasAssignee"].(bool); ok {
		if flag {
			query.Set("hasAssignee", "Y")
		} else {
			query.Set("hasAssignee", "N")
		}
	}
	for _, cursor := range []string{"next", "prev"} {
		if record, ok := input[cursor].(map[string]any); ok {
			helpdeskSetQuery(query, cursor+".value", record["value"])
			helpdeskSetQuery(query, cursor+".ID", record["ID"])
		}
	}
}

func helpdeskTicketBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for _, key := range []string{"status", "priority", "teamIDs", "tagIDs", "isPrivate", "customFields"} {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if text, ok := input["subject"].(string); ok && strings.TrimSpace(text) != "" {
		body["subject"] = strings.TrimSpace(text)
	}
	for key, dst := range map[string]string{"requester": "requester", "cc": "cc", "message": "message"} {
		if value, ok := input[key]; ok && value != nil {
			body[dst] = value
		}
	}
	if message, ok := body["message"].(map[string]any); ok {
		text, _ := message["text"].(string)
		if strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "message text must not be blank.")
		}
		message["text"] = strings.TrimSpace(text)
	}
	if ids, ok := input["followerIds"]; ok && ids != nil {
		body["followers"] = ids
	}
	if author, ok := input["authorType"].(string); ok && author != "" {
		body["author"] = map[string]any{"type": author}
	}
	if assignment, ok := input["assignment"].(map[string]any); ok {
		team, _ := assignment["teamId"].(string)
		agent, _ := assignment["agentId"].(string)
		team, agent = strings.TrimSpace(team), strings.TrimSpace(agent)
		if team == "" && agent == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "assignment must include teamId or agentId.")
		}
		nested := map[string]any{}
		if team != "" {
			nested["team"] = map[string]any{"ID": team}
		}
		if agent != "" {
			nested["agent"] = map[string]any{"ID": agent}
		}
		body["assignment"] = nested
	}

	return body, nil
}

func helpdeskCursor(items []any, sortBy string, index int) any {
	if index < 0 || index >= len(items) {
		return nil
	}
	record, ok := items[index].(map[string]any)
	if !ok {
		return nil
	}
	id, _ := record["ID"].(string)
	value := helpdeskScalar(record[sortBy])
	id, value = strings.TrimSpace(id), strings.TrimSpace(value)
	if id == "" || value == "" {
		return nil
	}

	return map[string]any{"value": value, "ID": id}
}

func helpdeskHeaderInt(headers http.Header, name string) any {
	text := headers.Get(name)
	if text == "" {
		return nil
	}
	parsed, err := strconv.Atoi(text)
	if err != nil {
		return nil
	}

	return parsed
}

func helpdeskSetQuery(query url.Values, key string, value any) {
	if text := helpdeskScalar(value); text != "" {
		query.Set(key, text)
	}
}

func helpdeskList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text := helpdeskScalar(item); text != "" {
			values = append(values, text)
		}
	}

	return values
}

func helpdeskScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func helpdeskErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if nested, ok := record["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && text != "" {
				return text
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return fmt.Sprintf("HelpDesk request failed with status %d", status)
}
