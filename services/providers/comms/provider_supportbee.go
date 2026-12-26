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

type supportbeeCredential struct {
	APIKey   string         `json:"apiKey"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

type supportbeeExecutor struct {
	client  *http.Client
	baseURL string // optional override for tests
}

func NewSupportbeeExecutor() *supportbeeExecutor {
	return &supportbeeExecutor{client: http.DefaultClient}
}

type supportbeeRoute struct {
	method   string
	path     string
	pathKeys []string
	query    []string
	kind     string
}

var supportbeeTicketQuery = []string{
	"query", "per_page", "page", "archived", "spam", "trash", "replies",
	"max_replies", "assigned_user", "assigned_team", "label", "since", "until", "sort_by",
	"requester_emails", "total_only",
}

var supportbeeRoutes = map[string]supportbeeRoute{
	"supportbee.list_tickets":             {method: http.MethodGet, path: "/tickets", query: supportbeeTicketQuery, kind: "tickets"},
	"supportbee.search_tickets":           {method: http.MethodGet, path: "/tickets/search", query: supportbeeTicketQuery, kind: "tickets"},
	"supportbee.get_ticket":               {method: http.MethodGet, path: "/tickets/%s", pathKeys: []string{"id"}, kind: "ticket"},
	"supportbee.create_ticket":            {method: http.MethodPost, path: "/tickets", kind: "ticket"},
	"supportbee.list_ticket_replies":      {method: http.MethodGet, path: "/tickets/%s/replies", pathKeys: []string{"ticket_id"}, kind: "replies"},
	"supportbee.get_ticket_reply":         {method: http.MethodGet, path: "/tickets/%s/replies/%s", pathKeys: []string{"ticket_id", "reply_id"}, kind: "reply"},
	"supportbee.create_ticket_reply":      {method: http.MethodPost, path: "/tickets/%s/replies", pathKeys: []string{"ticket_id"}, kind: "reply"},
	"supportbee.list_ticket_comments":     {method: http.MethodGet, path: "/tickets/%s/comments", pathKeys: []string{"ticket_id"}, kind: "comments"},
	"supportbee.create_ticket_comment":    {method: http.MethodPost, path: "/tickets/%s/comments", pathKeys: []string{"ticket_id"}, kind: "comment"},
	"supportbee.list_labels":              {method: http.MethodGet, path: "/labels", kind: "labels"},
	"supportbee.add_label_to_ticket":      {method: http.MethodPost, path: "/tickets/%s/labels/%s", pathKeys: []string{"ticket_id", "label_name"}, kind: "label"},
	"supportbee.remove_label_from_ticket": {method: http.MethodDelete, path: "/tickets/%s/labels/%s", pathKeys: []string{"ticket_id", "label_name"}, kind: "ok"},
	"supportbee.list_users":               {method: http.MethodGet, path: "/users", query: []string{"with_invited", "with_roles", "type"}, kind: "users"},
	"supportbee.get_user":                 {method: http.MethodGet, path: "/users/%s", pathKeys: []string{"id"}, query: []string{"max_tickets"}, kind: "user"},
	"supportbee.create_user":              {method: http.MethodPost, path: "/users", kind: "user"},
	"supportbee.update_user":              {method: http.MethodPut, path: "/users/%s", pathKeys: []string{"id"}, kind: "user"},
	"supportbee.list_teams":               {method: http.MethodGet, path: "/teams", query: []string{"with_users", "user"}, kind: "teams"},
}

func (e *supportbeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential supportbeeCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SupportBee Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	company := providers.ProviderOptionalString(credential.Values, "company")
	if company == "" {
		company = providers.ProviderOptionalString(credential.Metadata, "company")
	}
	if secret == "" || !supportbeeValidCompany(company) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SupportBee Connection credential needs an apiKey and a valid company subdomain.")
	}
	company = strings.ToLower(company)
	route, ok := supportbeeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	for _, key := range route.pathKeys {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "%s", providers.JSEncode(value), 1)
	}
	query := url.Values{}
	for _, key := range route.query {
		value := input[key]
		if value == nil || value == "" {
			continue
		}
		if items, ok := value.([]any); ok {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, providers.ProviderQueryString(item))
			}
			query.Set(key, strings.Join(parts, ","))
			continue
		}
		query.Set(key, providers.ProviderQueryString(value))
	}
	companyBase := e.baseURL
	if companyBase == "" {
		companyBase = "https://" + company + ".supportbee.com"
	}
	callURL := companyBase + path
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "Bearer " + secret, "accept": "application/json"}
	var body any
	if supportbeeHasBody(req.ActionID) {
		payload := supportbeeBody(req.ActionID, input)
		if payload == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "SupportBee request body is invalid or missing required fields.")
		}
		body = payload
		headers["content-type"] = "application/json"
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: route.method, URL: callURL, Headers: headers, Body: body,
	}, "SupportBee", secret, true)
	if err != nil {
		return nil, err
	}
	if route.kind == "ok" {
		return map[string]any{"ok": true}, nil
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "SupportBee response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return supportbeeOutput(route.kind, payload), nil
}

func supportbeeValidCompany(company string) bool {
	if company == "" || strings.HasPrefix(company, "-") || strings.HasSuffix(company, "-") {
		return false
	}
	for _, char := range company {
		if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '-' {
			return false
		}
	}
	return true
}

func supportbeeHasBody(action string) bool {
	switch action {
	case "supportbee.create_ticket", "supportbee.create_ticket_reply", "supportbee.create_ticket_comment",
		"supportbee.create_user", "supportbee.update_user":
		return true
	default:
		return false
	}
}

func supportbeeBody(action string, input map[string]any) any {
	switch action {
	case "supportbee.create_ticket":
		content := supportbeeContent(input, true)
		if content == nil {
			return nil
		}
		ticket := providers.ProviderPickMap(input, "subject", "requester_name", "requester_email", "cc", "bcc", "notify_requester", "forwarding_address_id")
		ticket["content"] = content
		return map[string]any{"ticket": ticket}
	case "supportbee.create_ticket_reply":
		content := supportbeeContent(input, true)
		if content == nil {
			return nil
		}
		reply := providers.ProviderPickMap(input, "on_behalf_of", "cc", "bcc")
		reply["content"] = content
		return map[string]any{"reply": reply}
	case "supportbee.create_ticket_comment":
		content := supportbeeContent(input, false)
		if content == nil {
			return nil
		}
		return map[string]any{"content": content}
	case "supportbee.create_user", "supportbee.update_user":
		name, _ := input["name"].(string)
		userType, _ := input["type"].(string)
		if userType == "" {
			userType = "user"
		}
		email, _ := input["email"].(string)
		if name == "" || (userType != "customer_group" && email == "") {
			return nil
		}
		user := providers.ProviderPickMap(input, "name", "email", "role", "team_ids", "type", "can_members_access_group_tickets", "email_domains")
		return map[string]any{"user": user}
	default:
		return nil
	}
}

func supportbeeContent(input map[string]any, withAttachments bool) map[string]any {
	content := providers.ProviderPickMap(input, "text", "html")
	if withAttachments {
		if ids, ok, err := providers.ProviderOptionalList(input, "attachment_ids"); err == nil && ok {
			content["attachment_ids"] = ids
		}
	}
	if content["text"] == nil && content["html"] == nil {
		return nil
	}
	return content
}

func supportbeeOutput(kind string, payload map[string]any) map[string]any {
	switch kind {
	case "tickets":
		return map[string]any{
			"tickets":      supportbeeArray(payload, "tickets"),
			"current_page": supportbeeNullableInt(payload["current_page"]),
			"per_page":     supportbeeNullableInt(payload["per_page"]),
			"total_pages":  supportbeeNullableInt(payload["total_pages"]),
			"total":        supportbeeNullableInt(payload["total"]),
			"raw":          payload,
		}
	case "ticket":
		return map[string]any{"ticket": supportbeeObject(payload, "ticket"), "raw": payload}
	case "replies":
		return map[string]any{"replies": supportbeeArray(payload, "replies"), "raw": payload}
	case "reply":
		return map[string]any{"reply": supportbeeObject(payload, "reply"), "raw": payload}
	case "comments":
		return map[string]any{"comments": supportbeeArray(payload, "comments"), "raw": payload}
	case "comment":
		return map[string]any{"comment": supportbeeObject(payload, "comment"), "raw": payload}
	case "labels":
		return map[string]any{"labels": supportbeeArray(payload, "labels"), "raw": payload}
	case "label":
		return map[string]any{"label": supportbeeObject(payload, "label"), "raw": payload}
	case "users":
		return map[string]any{"users": supportbeeArray(payload, "users"), "raw": payload}
	case "user":
		return map[string]any{"user": supportbeeObject(payload, "user"), "raw": payload}
	case "teams":
		return map[string]any{"teams": supportbeeArray(payload, "teams"), "raw": payload}
	default:
		return map[string]any{"raw": payload}
	}
}

func supportbeeArray(payload map[string]any, key string) []any {
	if items, ok := payload[key].([]any); ok {
		return items
	}
	return []any{}
}

func supportbeeObject(payload map[string]any, key string) map[string]any {
	if nested, ok := payload[key].(map[string]any); ok {
		return nested
	}
	return payload
}

func supportbeeNullableInt(value any) any {
	if parsed, ok := providers.ProviderInteger(value); ok {
		return parsed
	}
	if number, ok := value.(json.Number); ok {
		if parsed, err := strconv.Atoi(number.String()); err == nil {
			return parsed
		}
	}
	return nil
}
