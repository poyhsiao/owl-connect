package marketing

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

const activeTrailBaseURL = "https://webapi.mymarketing.co.il/api"

// activeTrailExecutor implements the ActiveTrail contact, group and balance
// actions.
type activeTrailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewActiveTrailExecutor() *activeTrailExecutor {
	return &activeTrailExecutor{client: http.DefaultClient, baseURL: activeTrailBaseURL}
}

func (e *activeTrailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "active_trail.get_account_balance", "active_trail.list_contacts", "active_trail.get_contact",
		"active_trail.create_contact", "active_trail.update_contact", "active_trail.delete_contact",
		"active_trail.list_groups", "active_trail.get_group", "active_trail.create_group",
		"active_trail.update_group", "active_trail.delete_group", "active_trail.list_group_members",
		"active_trail.add_group_member", "active_trail.remove_group_member":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "ActiveTrail", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "active_trail.get_account_balance":
		payload, err := e.request(ctx, auth, http.MethodGet, "/account/balance", nil, nil)
		if err != nil {
			return nil, err
		}
		return activeTrailNormalizeBalance(payload)
	case "active_trail.list_contacts":
		payload, err := e.request(ctx, auth, http.MethodGet, "/contacts", activeTrailContactQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}
		items, err := activeTrailArray(payload, "ActiveTrail contacts")
		if err != nil {
			return nil, err
		}
		contacts, err := activeTrailNormalizeContacts(items)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contacts": contacts}, nil
	case "active_trail.get_contact":
		id, err := activeTrailRequiredInputInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/contacts/"+strconv.Itoa(id), nil, nil)
		if err != nil {
			return nil, err
		}
		contact, err := activeTrailNormalizeContact(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": contact}, nil
	case "active_trail.create_contact":
		payload, err := e.request(ctx, auth, http.MethodPost, "/contacts", nil, req.Input)
		if err != nil {
			return nil, err
		}
		contact, err := activeTrailNormalizeContact(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": contact}, nil
	case "active_trail.update_contact":
		id, err := activeTrailRequiredInputInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body := activeTrailWithout(req.Input, "id")
		payload, err := e.request(ctx, auth, http.MethodPut, "/contacts/"+strconv.Itoa(id), nil, body)
		if err != nil {
			return nil, err
		}
		if payload == nil {
			payload = activeTrailWithID(body, id)
		}
		contact, err := activeTrailNormalizeContact(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": contact}, nil
	case "active_trail.delete_contact":
		id, err := activeTrailRequiredInputInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodDelete, "/contacts/"+strconv.Itoa(id), nil, nil)
		if err != nil {
			return nil, err
		}
		return activeTrailDeleteResult(payload), nil
	case "active_trail.list_groups":
		query := url.Values{}
		activeTrailSetText(query, "SearchTerm", req.Input, "search_term")
		activeTrailSetNumber(query, "Page", req.Input, "page")
		activeTrailSetNumber(query, "Limit", req.Input, "limit")
		payload, err := e.request(ctx, auth, http.MethodGet, "/groups", query, nil)
		if err != nil {
			return nil, err
		}
		items, err := activeTrailArray(payload, "ActiveTrail groups")
		if err != nil {
			return nil, err
		}
		groups := make([]any, 0, len(items))
		for _, item := range items {
			group, err := activeTrailNormalizeGroup(item)
			if err != nil {
				return nil, err
			}
			groups = append(groups, group)
		}
		return map[string]any{"groups": groups}, nil
	case "active_trail.get_group":
		id, err := activeTrailRequiredInputInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/groups/"+strconv.Itoa(id), nil, nil)
		if err != nil {
			return nil, err
		}
		group, err := activeTrailNormalizeGroup(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"group": group}, nil
	case "active_trail.create_group":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodPost, "/groups", nil, map[string]any{"name": name})
		if err != nil {
			return nil, err
		}
		group, err := activeTrailNormalizeGroup(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"group": group}, nil
	case "active_trail.update_group":
		id, err := activeTrailRequiredInputInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodPut, "/groups/"+strconv.Itoa(id), nil, map[string]any{"name": name})
		if err != nil {
			return nil, err
		}
		if payload == nil {
			payload = map[string]any{"id": id, "name": name}
		}
		group, err := activeTrailNormalizeGroup(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"group": group}, nil
	case "active_trail.delete_group":
		id, err := activeTrailRequiredInputInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodDelete, "/groups/"+strconv.Itoa(id), nil, nil)
		if err != nil {
			return nil, err
		}
		return activeTrailDeleteResult(payload), nil
	case "active_trail.list_group_members":
		groupID, err := activeTrailRequiredInputInt(req.Input, "group_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/groups/"+strconv.Itoa(groupID)+"/members", activeTrailContactQuery(activeTrailWithout(req.Input, "group_id")), nil)
		if err != nil {
			return nil, err
		}
		record, err := activeTrailObject(payload, "ActiveTrail group members response")
		if err != nil {
			return nil, err
		}
		items, err := activeTrailArray(record["contacts"], "ActiveTrail group members")
		if err != nil {
			return nil, err
		}
		contacts, err := activeTrailNormalizeContacts(items)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"count":    activeTrailNullableInt(record["count"]),
			"contacts": contacts,
			"data":     record,
		}, nil
	case "active_trail.add_group_member":
		groupID, err := activeTrailRequiredInputInt(req.Input, "group_id")
		if err != nil {
			return nil, err
		}
		body := activeTrailWithout(req.Input, "group_id")
		payload, err := e.request(ctx, auth, http.MethodPost, "/groups/"+strconv.Itoa(groupID)+"/members", nil, body)
		if err != nil {
			return nil, err
		}
		contact, err := activeTrailNormalizeContact(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": contact}, nil
	default:
		groupID, err := activeTrailRequiredInputInt(req.Input, "group_id")
		if err != nil {
			return nil, err
		}
		memberID, err := activeTrailRequiredInputInt(req.Input, "member_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodDelete, "/groups/"+strconv.Itoa(groupID)+"/members/"+strconv.Itoa(memberID), nil, nil)
		if err != nil {
			return nil, err
		}
		return activeTrailDeleteResult(payload), nil
	}
}

func (e *activeTrailExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body map[string]any) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"authorization": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	var payload any
	text := strings.TrimSpace(string(raw))
	if text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ActiveTrail returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := activeTrailErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "ActiveTrail request failed"
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	return payload, nil
}

func activeTrailErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "Message", "error", "Error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func activeTrailContactQuery(input map[string]any) url.Values {
	query := url.Values{}
	activeTrailSetText(query, "CustomerStates", input, "customer_state")
	activeTrailSetText(query, "SearchTerm", input, "search_term")
	activeTrailSetText(query, "FromDate", input, "from_date")
	activeTrailSetText(query, "ToDate", input, "to_date")
	activeTrailSetNumber(query, "Page", input, "page")
	activeTrailSetNumber(query, "Limit", input, "limit")

	return query
}

func activeTrailSetText(query url.Values, name string, input map[string]any, key string) {
	if text, ok := input[key].(string); ok && strings.TrimSpace(text) != "" {
		query.Set(name, text)
	}
}

func activeTrailSetNumber(query url.Values, name string, input map[string]any, key string) {
	value, ok := input[key]
	if !ok || value == nil {
		return
	}
	switch typed := value.(type) {
	case float64:
		query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Set(name, strconv.Itoa(typed))
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(name, typed)
		}
	}
}

func activeTrailNormalizeBalance(payload any) (any, error) {
	record, err := activeTrailObject(payload, "ActiveTrail account balance")
	if err != nil {
		return nil, err
	}
	email, err := activeTrailObject(record["email"], "ActiveTrail email balance")
	if err != nil {
		return nil, err
	}
	sms, err := activeTrailObject(record["sms"], "ActiveTrail SMS balance")
	if err != nil {
		return nil, err
	}
	coupons, err := activeTrailObject(record["coupons"], "ActiveTrail coupon balance")
	if err != nil {
		return nil, err
	}

	return map[string]any{"email": email, "sms": sms, "coupons": coupons, "data": record}, nil
}

func activeTrailNormalizeContacts(items []any) ([]any, error) {
	contacts := make([]any, 0, len(items))
	for _, item := range items {
		contact, err := activeTrailNormalizeContact(item)
		if err != nil {
			return nil, err
		}
		contacts = append(contacts, contact)
	}

	return contacts, nil
}

func activeTrailNormalizeGroup(value any) (map[string]any, error) {
	record, err := activeTrailObject(value, "ActiveTrail group")
	if err != nil {
		return nil, err
	}
	id, err := activeTrailRequiredInt(record["id"], "id")
	if err != nil {
		return nil, err
	}
	name, err := activeTrailRequiredString(record["name"], "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":             id,
		"name":           name,
		"active_counter": activeTrailNullableInt(record["active_counter"]),
		"counter":        activeTrailNullableInt(record["counter"]),
		"created":        activeTrailRawStringOrNull(record["created"]),
		"last_generated": activeTrailRawStringOrNull(record["last_generated"]),
		"data":           record,
	}, nil
}

func activeTrailNormalizeContact(value any) (map[string]any, error) {
	record, err := activeTrailObject(value, "ActiveTrail contact")
	if err != nil {
		return nil, err
	}
	id, err := activeTrailRequiredInt(record["id"], "id")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":         id,
		"state":      activeTrailRawStringOrNull(record["state"]),
		"is_optined": activeTrailOptionalBoolOrNull(record["is_optined"]),
		"email":      activeTrailRawStringOrNull(record["email"]),
		"sms":        activeTrailRawStringOrNull(record["sms"]),
		"first_name": activeTrailRawStringOrNull(record["first_name"]),
		"last_name":  activeTrailRawStringOrNull(record["last_name"]),
		"data":       record,
	}, nil
}

func activeTrailDeleteResult(payload any) map[string]any {
	return map[string]any{"deleted": true, "data": payload}
}

func activeTrailObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", label)
	}

	return record, nil
}

func activeTrailArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", label)
	}

	return items, nil
}

func activeTrailRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "ActiveTrail response missing string field: %s", field)
	}

	return text, nil
}

func activeTrailRequiredInt(value any, field string) (int, error) {
	switch typed := value.(type) {
	case int:
		return typed, nil
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), nil
		}
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return parsed, nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "ActiveTrail response missing integer field: %s", field)
}

func activeTrailNullableInt(value any) any {
	switch typed := value.(type) {
	case int:
		return typed
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return parsed
		}
	}

	return nil
}

func activeTrailRawStringOrNull(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func activeTrailOptionalBoolOrNull(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func activeTrailRequiredInputInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func activeTrailWithout(input map[string]any, name string) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if key == name {
			continue
		}
		out[key] = value
	}

	return out
}

func activeTrailWithID(input map[string]any, id int) map[string]any {
	out := make(map[string]any, len(input)+1)
	for key, value := range input {
		out[key] = value
	}
	out["id"] = id

	return out
}
