package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zendeskAPIBaseURL = "https://sample.zendesk.com"

type ZendeskRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var zendeskRequiredFields = map[string][]string{
	"zendesk.create_ticket":      []string{"subject"},
	"zendesk.get_current_user":   nil,
	"zendesk.get_organization":   nil,
	"zendesk.get_ticket":         nil,
	"zendesk.get_user":           nil,
	"zendesk.list_organizations": nil,
	"zendesk.list_tickets":       nil,
	"zendesk.list_users":         nil,
	"zendesk.reply_to_ticket":    []string{"ticketId", "body"},
	"zendesk.search_users":       nil,
	"zendesk.update_ticket":      []string{"ticketId"},
}

var zendeskRoutes = map[string]ZendeskRoute{
	"zendesk.create_ticket": {
		Method: "POST",
		Path:   "/api/v2/tickets.json",
	},
	"zendesk.get_current_user": {
		Method: "GET",
		Path:   "/api/v2/users/me.json",
	},
	"zendesk.get_organization": {
		Method: "GET",
		Path:   "/api/v2/organizations/{organizationId}.json",
		PathMap: map[string]string{
			"{organizationId}": "organizationId",
		},
		ExtraRequired: []string{"organizationId"},
	},
	"zendesk.get_ticket": {
		Method: "GET",
		Path:   "/api/v2/tickets/{ticketId}.json",
		PathMap: map[string]string{
			"{ticketId}": "ticketId",
		},
		ExtraRequired: []string{"ticketId"},
	},
	"zendesk.get_user": {
		Method: "GET",
		Path:   "/api/v2/users/{userId}.json",
		PathMap: map[string]string{
			"{userId}": "userId",
		},
		ExtraRequired: []string{"userId"},
	},
	"zendesk.list_organizations": {
		Method: "GET",
		Path:   "/api/v2/organizations.json",
		QueryMap: map[string]string{
			"page":     "page",
			"per_page": "perPage",
		},
	},
	"zendesk.list_tickets": {
		Method: "GET",
		Path:   "/api/v2/tickets.json",
		QueryMap: map[string]string{
			"external_id":  "externalId",
			"page":         "page",
			"page[after]":  "pageAfter",
			"page[before]": "pageBefore",
			"page[size]":   "pageSize",
			"per_page":     "perPage",
			"sort_by":      "sortBy",
			"sort_order":   "sortOrder",
		},
	},
	"zendesk.list_users": {
		Method: "GET",
		Path:   "/api/v2/users.json",
		QueryMap: map[string]string{
			"external_id":    "externalId",
			"page":           "page",
			"page[after]":    "pageAfter",
			"page[size]":     "pageSize",
			"per_page":       "perPage",
			"permission_set": "permissionSet",
			"role":           "role",
			"role[]":         "roleList",
		},
	},
	"zendesk.reply_to_ticket": {
		Method: "PUT",
		Path:   "/api/v2/tickets/{ticketId}.json",
		PathMap: map[string]string{
			"{ticketId}": "ticketId",
		},
		ExtraRequired: []string{"ticketId", "body"},
	},
	"zendesk.search_users": {
		Method: "GET",
		Path:   "/api/v2/users/search.json",
		QueryMap: map[string]string{
			"page":     "page",
			"per_page": "perPage",
		},
	},
	"zendesk.update_ticket": {
		Method: "PUT",
		Path:   "/api/v2/tickets/{ticketId}.json",
		PathMap: map[string]string{
			"{ticketId}": "ticketId",
		},
		ExtraRequired: []string{"ticketId"},
	},
}

type ZendeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZendeskExecutor() *ZendeskExecutor {
	return &ZendeskExecutor{client: http.DefaultClient, baseURL: zendeskAPIBaseURL}
}

func (e *ZendeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zendeskRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Zendesk")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Zendesk", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for k, v := range credential.Extra {
		if text, ok := v.(string); ok {
			values[k] = text
		}
	}
	for _, key := range []string{"values", "metadata"} {
		if nested, ok := credential.Extra[key].(map[string]any); ok {
			for k, v := range nested {
				if text, ok := v.(string); ok {
					values[k] = text
				}
			}
		}
	}
	zendeskBase := zendeskBaseURL(values, e.baseURL)

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zendeskRequiredFields[req.ActionID] {
		if err := zendeskRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zendeskRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zendeskPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zendeskPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	if req.ActionID == "zendesk.search_users" {
		email := providers.ProviderOptionalString(input, "email")
		name := providers.ProviderOptionalString(input, "name")
		if email == "" && name == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "email or name is required.")
		}
		terms := make([]string, 0, 2)
		if email != "" {
			terms = append(terms, "email:\""+strings.ReplaceAll(email, "\"", "\\\"")+"\"")
		}
		if name != "" {
			terms = append(terms, "name:\""+strings.ReplaceAll(name, "\"", "\\\"")+"\"")
		}
		query.Set("query", strings.Join(terms, " "))
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(zendeskBase, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := zendeskTicketBody(input, req.ActionID)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Zendesk"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Zendesk"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Zendesk"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zendeskBuildBody(input map[string]any, route ZendeskRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func zendeskRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func zendeskPathValue(input map[string]any, name string) (string, error) {
	if err := zendeskRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zendeskBaseURL(values map[string]string, fallback string) string {
	if base := strings.TrimSpace(values["apiBaseUrl"]); base != "" {
		return strings.TrimRight(base, "/")
	}
	if base := strings.TrimSpace(values["baseUrl"]); base != "" {
		return strings.TrimRight(base, "/")
	}
	if sub := strings.TrimSpace(values["subdomain"]); sub != "" {
		sub = strings.ToLower(sub)
		sub = strings.TrimPrefix(sub, "https://")
		sub = strings.TrimSuffix(sub, ".zendesk.com")
		return "https://" + sub + ".zendesk.com"
	}
	return strings.TrimRight(fallback, "/")
}

func zendeskTicketBody(input map[string]any, action string) (any, error) {
	fields := map[string]any{}
	switch action {
	case "zendesk.reply_to_ticket":
		body := providers.ProviderOptionalString(input, "body")
		if body == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "body is required.")
		}
		comment := map[string]any{"body": body, "public": true}
		if value, ok := input["public"]; ok && value != nil {
			comment["public"] = value
		}
		fields["comment"] = comment
		if value, ok := input["assigneeId"]; ok && value != nil {
			fields["assignee_id"] = value
		}
	case "zendesk.create_ticket", "zendesk.update_ticket":
		for key, field := range map[string]string{
			"subject": "subject", "status": "status", "priority": "priority",
			"type": "ticketType", "assignee_id": "assigneeId", "group_id": "groupId",
			"organization_id": "organizationId", "requester_id": "requesterId",
			"external_id": "externalId", "due_at": "dueAt", "safe_update": "safeUpdate",
			"updated_stamp": "updatedStamp", "metadata": "metadata",
		} {
			if value, ok := input[field]; ok && value != nil {
				fields[key] = value
			}
		}
		comment := map[string]any{}
		if value := providers.ProviderOptionalString(input, "description"); value != "" {
			comment["body"] = value
		}
		if value := providers.ProviderOptionalString(input, "htmlDescription"); value != "" {
			comment["html_body"] = value
		}
		if value, ok := input["commentPublic"]; ok && value != nil {
			comment["public"] = value
		}
		if len(comment) > 0 {
			fields["comment"] = comment
		} else if action == "zendesk.create_ticket" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "description or htmlDescription is required.")
		}
		if requester, ok := input["requester"].(map[string]any); ok {
			nested := map[string]any{}
			if value, ok := requester["name"]; ok {
				nested["name"] = value
			}
			if value, ok := requester["email"]; ok {
				nested["email"] = value
			}
			if len(nested) > 0 {
				fields["requester"] = nested
			}
		}
		if tags, ok := input["tags"].([]any); ok {
			fields["tags"] = tags
		}
		if custom, ok := input["customFields"].([]any); ok {
			items := make([]any, 0, len(custom))
			for _, entry := range custom {
				record, ok := entry.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "customFields entries must be objects.")
				}
				items = append(items, map[string]any{"id": record["id"], "value": record["value"]})
			}
			if len(items) > 0 {
				fields["custom_fields"] = items
			}
		}
	}
	if len(fields) == 0 {
		return nil, nil
	}
	return map[string]any{"ticket": fields}, nil
}
