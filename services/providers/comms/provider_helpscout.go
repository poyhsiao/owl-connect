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

const helpscoutAPIBaseURL = "https://api.helpscout.net"

type HelpscoutRoute struct {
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

var helpscoutRequiredFields = map[string][]string{
	"helpscout.assign_conversation":                nil,
	"helpscout.create_conversation":                []string{"subject", "inboxId", "text"},
	"helpscout.create_customer":                    []string{"email"},
	"helpscout.create_note":                        []string{"conversationId", "text"},
	"helpscout.create_reply":                       []string{"conversationId", "customerId", "text"},
	"helpscout.get_conversation":                   []string{"conversationId"},
	"helpscout.get_customer":                       nil,
	"helpscout.get_saved_reply":                    nil,
	"helpscout.list_conversations":                 nil,
	"helpscout.list_customers":                     nil,
	"helpscout.list_inbox_custom_fields":           nil,
	"helpscout.list_inbox_folders":                 nil,
	"helpscout.list_inboxes":                       nil,
	"helpscout.list_saved_replies":                 []string{"inboxId"},
	"helpscout.list_tags":                          nil,
	"helpscout.list_threads":                       []string{"conversationId"},
	"helpscout.list_users":                         nil,
	"helpscout.list_workflows":                     nil,
	"helpscout.replace_conversation_custom_fields": nil,
	"helpscout.replace_conversation_tags":          nil,
	"helpscout.run_manual_workflow":                nil,
	"helpscout.set_conversation_status":            nil,
	"helpscout.snooze_conversation":                nil,
	"helpscout.unsnooze_conversation":              nil,
}

var helpscoutRoutes = map[string]HelpscoutRoute{
	"helpscout.assign_conversation": {
		Method: "PATCH",
		Path:   "/v3/conversations/{conversationId}",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		ExtraRequired: []string{"conversationId", "assignedUserId"},
	},
	"helpscout.create_conversation": {
		Method: "POST",
		Path:   "/v2/conversations",
		Body:   []string{"subject", "mailboxId", "customer", "type", "status", "threads", "userId", "assignedUserId", "autoReply", "tagNames", "customFields"},
	},
	"helpscout.create_customer": {
		Method: "POST",
		Path:   "/v2/customers",
		Body:   []string{"firstName", "lastName", "phone", "jobTitle", "location", "background", "organizationId", "emailType", "emails"},
	},
	"helpscout.create_note": {
		Method: "POST",
		Path:   "/v2/conversations/{conversationId}/notes",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		Body:          []string{"text", "userId"},
		ExtraRequired: []string{"conversationId", "text"},
	},
	"helpscout.create_reply": {
		Method: "POST",
		Path:   "/v2/conversations/{conversationId}/reply",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		Body:          []string{"customerId", "text", "draft", "userId", "cc", "bcc"},
		ExtraRequired: []string{"conversationId", "customerId", "text"},
	},
	"helpscout.get_conversation": {
		Method: "GET",
		Path:   "/v3/conversations/{conversationId}",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		QueryMap: map[string]string{
			"embed": "embedThreads",
		},
		ExtraRequired: []string{"conversationId"},
	},
	"helpscout.get_customer": {
		Method: "GET",
		Path:   "/v2/customers/{customerId}",
		PathMap: map[string]string{
			"{customerId}": "customerId",
		},
		ExtraRequired: []string{"customerId"},
	},
	"helpscout.get_saved_reply": {
		Method: "GET",
		Path:   "/v2/mailboxes/{inboxId}/saved-replies/{savedReplyId}",
		PathMap: map[string]string{
			"{inboxId}":      "inboxId",
			"{savedReplyId}": "savedReplyId",
		},
		ExtraRequired: []string{"inboxId", "savedReplyId"},
	},
	"helpscout.list_conversations": {
		Method: "GET",
		Path:   "/v2/conversations",
		Query:  []string{"page", "folderId", "status", "assignedUserId", "conversationNumber", "modifiedSince", "query", "sortField", "sortOrder", "embedThreads"},
		QueryMap: map[string]string{
			"mailbox": "inboxIds",
			"tag":     "tagNames",
		},
		QueryCSV: []string{"inboxIds", "tagNames"},
	},
	"helpscout.list_customers": {
		Method: "GET",
		Path:   "/v2/customers",
		QueryMap: map[string]string{
			"firstName":     "firstName",
			"lastName":      "lastName",
			"mailbox":       "inboxId",
			"modifiedSince": "modifiedSince",
			"query":         "email",
			"sortField":     "sortField",
			"sortOrder":     "sortOrder",
		},
	},
	"helpscout.list_inbox_custom_fields": {
		Method: "GET",
		Path:   "/v2/mailboxes/{inboxId}/fields",
		PathMap: map[string]string{
			"{inboxId}": "inboxId",
		},
		ExtraRequired: []string{"inboxId"},
	},
	"helpscout.list_inbox_folders": {
		Method: "GET",
		Path:   "/v2/mailboxes/{inboxId}/folders",
		PathMap: map[string]string{
			"{inboxId}": "inboxId",
		},
		ExtraRequired: []string{"inboxId"},
	},
	"helpscout.list_inboxes": {
		Method: "GET",
		Path:   "/v2/mailboxes",
		Query:  []string{"page"},
	},
	"helpscout.list_saved_replies": {
		Method: "GET",
		Path:   "/v2/mailboxes/{inboxId}/saved-replies",
		PathMap: map[string]string{
			"{inboxId}": "inboxId",
		},
		Query:         []string{"includeChatReplies"},
		ExtraRequired: []string{"inboxId"},
	},
	"helpscout.list_tags": {
		Method: "GET",
		Path:   "/v2/tags",
		Query:  []string{"page"},
	},
	"helpscout.list_threads": {
		Method: "GET",
		Path:   "/v3/conversations/{conversationId}/threads",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		Query:         []string{"page"},
		ExtraRequired: []string{"conversationId"},
	},
	"helpscout.list_users": {
		Method: "GET",
		Path:   "/v2/users",
		QueryMap: map[string]string{
			"email":   "email",
			"mailbox": "inboxId",
			"page":    "page",
		},
	},
	"helpscout.list_workflows": {
		Method: "GET",
		Path:   "/v2/workflows",
		QueryMap: map[string]string{
			"mailboxId": "inboxId",
			"page":      "page",
			"type":      "type",
		},
	},
	"helpscout.replace_conversation_custom_fields": {
		Method: "PUT",
		Path:   "/v2/conversations/{conversationId}/fields",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		Body:          []string{"fields", "customFields"},
		ExtraRequired: []string{"conversationId", "customFields"},
	},
	"helpscout.replace_conversation_tags": {
		Method: "PUT",
		Path:   "/v3/conversations/{conversationId}/tags",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		BodyMap: map[string]string{
			"tagNames": "tags",
		},
		ExtraRequired: []string{"conversationId", "tagNames"},
	},
	"helpscout.run_manual_workflow": {
		Method: "POST",
		Path:   "/v2/workflows/{workflowId}/run",
		PathMap: map[string]string{
			"{workflowId}": "workflowId",
		},
		Body:          []string{"conversationIds"},
		ExtraRequired: []string{"workflowId", "conversationIds"},
	},
	"helpscout.set_conversation_status": {
		Method: "PATCH",
		Path:   "/v3/conversations/{conversationId}",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		BodyMap: map[string]string{
			"status": "value",
		},
		FixedBody:     map[string]any{"op": "replace", "path": "/status"},
		ExtraRequired: []string{"conversationId", "status"},
	},
	"helpscout.snooze_conversation": {
		Method: "PUT",
		Path:   "/v2/conversations/{conversationId}/snooze",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		Body:          []string{"snoozedUntil", "unsnoozeOnCustomerReply"},
		ExtraRequired: []string{"conversationId", "snoozedUntil", "unsnoozeOnCustomerReply"},
	},
	"helpscout.unsnooze_conversation": {
		Method: "DELETE",
		Path:   "/v2/conversations/{conversationId}/snooze",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		ExtraRequired: []string{"conversationId"},
	},
}

type HelpscoutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHelpscoutExecutor() *HelpscoutExecutor {
	return &HelpscoutExecutor{client: http.DefaultClient, baseURL: helpscoutAPIBaseURL}
}

func (e *HelpscoutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := helpscoutRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Help Scout")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Help Scout", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range helpscoutRequiredFields[req.ActionID] {
		if err := helpscoutRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := helpscoutRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := helpscoutPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := helpscoutPathValue(input, key)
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
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := helpscoutBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Help Scout"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Help Scout"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Help Scout"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func helpscoutBuildBody(input map[string]any, route HelpscoutRoute) (any, error) {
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

func helpscoutRequireField(input map[string]any, name string) error {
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

func helpscoutPathValue(input map[string]any, name string) (string, error) {
	if err := helpscoutRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
