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

const (
	liveagentAPIPathPrefix = "/api/v3"
	liveagentDefaultScheme = "https"
)

// liveagentExecutor implements the LiveAgent ticket, contact, group and department actions.
type liveagentExecutor struct {
	client              *http.Client
	apiBaseURL          string
	AllowPrivateNetwork bool
}

func NewLiveagentExecutor() *liveagentExecutor {
	return &liveagentExecutor{client: http.DefaultClient}
}

func (e *liveagentExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "LiveAgent")
	if err != nil {
		return nil, err
	}
	apiBase, err := e.resolveAPIBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}

	method, path, query, body, err := liveagentRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := apiBase + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"apikey": secret}
	var raw []byte
	var status int
	if body != nil {
		headers["content-type"] = "application/json"
		raw, status, err = providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: method, URL: target, Body: body, Headers: headers,
		})
	} else {
		raw, status, err = providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: method, URL: target, Headers: headers,
		})
	}
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, liveagentErrorMessage(raw, status)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	return liveagentShapeResponse(req.ActionID, value)
}

func (e *liveagentExecutor) resolveAPIBaseURL(credentials string) (string, error) {
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The LiveAgent Connection credential must be JSON with apiKey and baseUrl.")
	}
	baseURL := strings.TrimSpace(credential.BaseURL)
	if baseURL == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The LiveAgent Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != liveagentDefaultScheme || parsed.Host == "" ||
		parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an https LiveAgent account root URL without a path or credentials.")
	}
	if e.apiBaseURL != "" {
		return e.apiBaseURL, nil
	}
	if !e.AllowPrivateNetwork && !providers.AllowPrivateNetwork() {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must target a public host.")
		}
	}
	return strings.TrimRight(baseURL, "/") + liveagentAPIPathPrefix, nil
}

func liveagentRequestSpec(action string, input map[string]any) (string, string, url.Values, any, error) {
	query := url.Values{}
	var body any
	switch action {
	case "liveagent.list_tickets", "liveagent.list_contacts", "liveagent.list_departments":
		if err := liveagentPageQuery(query, input); err != nil {
			return "", "", nil, nil, err
		}
		path := map[string]string{
			"liveagent.list_tickets":     "/tickets",
			"liveagent.list_contacts":    "/contacts",
			"liveagent.list_departments": "/departments",
		}[action]
		return http.MethodGet, path, query, nil, nil
	case "liveagent.get_ticket", "liveagent.update_ticket":
		id, err := providers.ProviderInputString(input, "ticketId")
		if err != nil {
			return "", "", nil, nil, err
		}
		if action == "liveagent.get_ticket" {
			return http.MethodGet, "/tickets/" + providers.JSEncode(id), query, nil, nil
		}
		body = liveagentPick(input, "owner_contactid", "departmentid", "agentid", "status", "subject", "tags", "custom_fields")
		if err := liveagentValidateEnums(input, "status"); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPut, "/tickets/" + providers.JSEncode(id), query, body, nil
	case "liveagent.create_ticket":
		for _, key := range []string{"useridentifier", "subject", "departmentid", "recipient", "message"} {
			if _, err := providers.ProviderInputString(input, key); err != nil {
				return "", "", nil, nil, err
			}
		}
		if err := liveagentValidateEnums(input, "status", "do_not_send_mail", "use_template", "is_html_message"); err != nil {
			return "", "", nil, nil, err
		}
		body = liveagentPick(input, "useridentifier", "subject", "departmentid", "recipient", "message",
			"recipient_name", "carbon_copies", "blind_carbon_copies", "status", "mail_message_id",
			"do_not_send_mail", "use_template", "is_html_message", "tags", "custom_fields")
		return http.MethodPost, "/tickets", query, body, nil
	case "liveagent.get_contact", "liveagent.update_contact":
		id, err := providers.ProviderInputString(input, "contactId")
		if err != nil {
			return "", "", nil, nil, err
		}
		if err := liveagentValidateEnums(input, "gender"); err != nil {
			return "", "", nil, nil, err
		}
		if action == "liveagent.get_contact" {
			return http.MethodGet, "/contacts/" + providers.JSEncode(id), query, nil, nil
		}
		return http.MethodPut, "/contacts/" + providers.JSEncode(id), query, liveagentContactBody(input), nil
	case "liveagent.create_contact":
		if err := liveagentValidateEnums(input, "gender"); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/contacts", query, liveagentContactBody(input), nil
	case "liveagent.list_groups":
		return http.MethodGet, "/groups", query, nil, nil
	case "liveagent.get_group":
		id, err := providers.ProviderInputString(input, "groupId")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/groups/" + providers.JSEncode(id), query, nil, nil
	case "liveagent.get_department":
		id, err := providers.ProviderInputString(input, "departmentId")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/departments/" + providers.JSEncode(id), query, nil, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func liveagentPageQuery(query url.Values, input map[string]any) error {
	if sortDir := providers.ProviderOptionalString(input, "sortDir"); sortDir != "" && sortDir != "ASC" && sortDir != "DESC" {
		return contract.Errorf(contract.ErrInvalidInput, "sortDir must be ASC or DESC.")
	}
	for inputKey, queryKey := range map[string]string{
		"page": "_page", "perPage": "_perPage", "from": "_from", "to": "_to",
		"sortDir": "_sortDir", "sortField": "_sortField", "filters": "_filters",
	} {
		value, present := input[inputKey]
		if !present || value == nil {
			continue
		}
		if inputKey == "sortDir" {
			text, _ := value.(string)
			if text != "ASC" && text != "DESC" {
				continue
			}
			query.Set(queryKey, text)
			continue
		}
		if number, ok, err := providers.ProviderOptionalInt(input, inputKey); err == nil && ok {
			if number > 0 {
				query.Set(queryKey, strconv.Itoa(number))
			}
			continue
		}
		if text := providers.ProviderStringOrEmpty(value); text != "" {
			query.Set(queryKey, text)
		}
	}

	return nil
}

func liveagentPick(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, present := input[key]; present && value != nil {
			out[key] = value
		}
	}

	return out
}

func liveagentContactBody(input map[string]any) map[string]any {
	return liveagentPick(input,
		"id", "company_id", "firstname", "lastname", "system_name", "description", "avatar_url",
		"gender", "language", "city", "countrycode", "ip", "emails", "phones", "groups",
		"job_position", "note", "useragent", "screen", "time_offset", "latitude", "longitude", "custom_fields")
}

func liveagentValidateEnums(input map[string]any, keys ...string) error {
	enums := map[string][]string{
		"gender":           {"M", "F", "O", "X"},
		"status":           {"I", "N", "T", "P", "R", "X", "B", "A", "C", "W", "L"},
		"do_not_send_mail": {"Y", "N"},
		"use_template":     {"Y", "N"},
		"is_html_message":  {"Y", "N"},
	}
	for _, key := range keys {
		text := providers.ProviderOptionalString(input, key)
		if text == "" {
			continue
		}
		allowed := false
		for _, option := range enums[key] {
			if text == option {
				allowed = true
				break
			}
		}
		if !allowed {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", key, strings.Join(enums[key], ", "))
		}
	}

	return nil
}

func liveagentShapeResponse(action string, value any) (any, error) {
	normalize := func(record map[string]any, kind string) map[string]any {
		out := map[string]any{"raw": record}
		switch kind {
		case "ticket":
			for _, key := range []string{"id", "code", "subject", "status", "departmentid", "agentid", "owner_contactid", "owner_email", "owner_name"} {
				out[key] = liveagentNullableString(record[key])
			}
			out["tags"] = liveagentDelimitedList(record["tags"])
		case "ticketListItem":
			for _, key := range []string{"conversationid", "code", "subject", "status", "departmentid", "agentid", "contactid"} {
				out[key] = liveagentNullableString(record[key])
			}
			out["ownerEmail"] = liveagentNullableString(liveagentFirst(record, "owner_email", "emails"))
			out["ownerName"] = liveagentNullableString(liveagentFirst(record, "owner_name", "firstname", "lastname"))
			out["datecreated"] = liveagentNullableString(liveagentFirst(record, "datecreated", "date_created"))
			out["datechanged"] = liveagentNullableString(liveagentFirst(record, "datechanged", "date_changed"))
			out["tags"] = liveagentDelimitedList(record["tags"])
		case "contact":
			for _, key := range []string{"id", "firstname", "lastname", "system_name", "type", "registration_email"} {
				out[key] = liveagentNullableString(record[key])
			}
			for _, key := range []string{"emails", "phones", "groups"} {
				out[key] = liveagentStringArray(record[key])
			}
		case "group":
			for _, key := range []string{"id", "name", "color", "background_color"} {
				out[key] = liveagentNullableString(record[key])
			}
		case "department":
			for _, key := range []string{"department_id", "name", "online_status", "mailaccount_id"} {
				out[key] = liveagentNullableString(record[key])
			}
			out["agent_count"] = record["agent_count"]
			out["agent_ids"] = liveagentStringArray(record["agent_ids"])
		}
		return out
	}
	firstObject := func(v any, kind string) (map[string]any, error) {
		if list, ok := v.([]any); ok {
			if len(list) == 0 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "LiveAgent returned an invalid response.")
			}
			record, ok := list[0].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "LiveAgent returned an invalid response.")
			}
			return normalize(record, kind), nil
		}
		record, ok := v.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LiveAgent returned an invalid response.")
		}
		return normalize(record, kind), nil
	}
	objectArray := func(v any, kind string) ([]any, error) {
		list, ok := v.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LiveAgent returned an invalid response.")
		}
		out := make([]any, 0, len(list))
		for _, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "LiveAgent returned an invalid response.")
			}
			out = append(out, normalize(record, kind))
		}
		return out, nil
	}

	switch action {
	case "liveagent.list_tickets":
		rows := value
		raw := value
		if object, ok := value.(map[string]any); ok {
			if list, ok := object["rows"].([]any); ok {
				rows, raw = list, object
			}
		}
		tickets, err := objectArray(rows, "ticketListItem")
		if err != nil {
			return nil, err
		}
		return map[string]any{"tickets": tickets, "raw": raw}, nil
	case "liveagent.get_ticket", "liveagent.create_ticket", "liveagent.update_ticket":
		out, err := firstObject(value, "ticket")
		if err != nil {
			return nil, err
		}
		return map[string]any{"ticket": out}, nil
	case "liveagent.list_contacts":
		contacts, err := objectArray(value, "contact")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contacts": contacts, "raw": value}, nil
	case "liveagent.get_contact", "liveagent.create_contact", "liveagent.update_contact":
		out, err := firstObject(value, "contact")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": out}, nil
	case "liveagent.list_groups":
		groups, err := objectArray(value, "group")
		if err != nil {
			return nil, err
		}
		return map[string]any{"groups": groups, "raw": value}, nil
	case "liveagent.get_group":
		out, err := firstObject(value, "group")
		if err != nil {
			return nil, err
		}
		return map[string]any{"group": out}, nil
	case "liveagent.list_departments":
		departments, err := objectArray(value, "department")
		if err != nil {
			return nil, err
		}
		return map[string]any{"departments": departments, "raw": value}, nil
	default:
		out, err := firstObject(value, "department")
		if err != nil {
			return nil, err
		}
		return map[string]any{"department": out}, nil
	}
}

func liveagentNullableString(value any) any {
	if text := providers.ProviderStringOrEmpty(value); text != "" {
		return text
	}
	if value != nil {
		if number, ok := value.(float64); ok {
			return providers.ProviderStringValue(number)
		}
	}
	return nil
}

func liveagentFirst(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, present := record[key]; present && value != nil {
			if text := providers.ProviderStringOrEmpty(value); text != "" {
				return text
			}
			if list, ok := value.([]any); ok {
				for _, item := range list {
					if text := providers.ProviderStringOrEmpty(item); text != "" {
						return text
					}
				}
			}
		}
	}
	return nil
}

func liveagentStringArray(value any) any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func liveagentDelimitedList(value any) any {
	if text := providers.ProviderStringOrEmpty(value); text != "" {
		parts := strings.Split(text, ",")
		out := make([]any, 0, len(parts))
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		if len(out) > 0 {
			return out
		}
		return nil
	}
	return liveagentStringArray(value)
}

func liveagentErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "LiveAgent")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	if text := providers.ProviderStringOrEmpty(object["error"]); text != "" {
		return text
	}
	if nested, ok := object["error"].(map[string]any); ok {
		for _, key := range []string{"message", "description"} {
			if text := providers.ProviderStringOrEmpty(nested[key]); text != "" {
				return text
			}
		}
	}
	for _, key := range []string{"message", "error_description"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
