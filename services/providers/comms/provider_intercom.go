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

const intercomAPIBaseURL = "https://api.intercom.io"

type IntercomRoute struct {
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

var intercomRequiredFields = map[string][]string{
	"intercom.close_conversation":         []string{"conversationId", "adminId"},
	"intercom.create_contact":             nil,
	"intercom.get_admin":                  nil,
	"intercom.get_article":                nil,
	"intercom.get_company":                nil,
	"intercom.get_contact":                nil,
	"intercom.get_contact_by_external_id": nil,
	"intercom.get_conversation":           []string{"conversationId"},
	"intercom.get_counts":                 nil,
	"intercom.get_current_admin":          nil,
	"intercom.get_job_status":             nil,
	"intercom.get_ticket":                 nil,
	"intercom.list_admins":                nil,
	"intercom.list_articles":              nil,
	"intercom.list_companies":             nil,
	"intercom.list_contacts":              nil,
	"intercom.list_conversations":         nil,
	"intercom.list_events":                nil,
	"intercom.list_tags":                  nil,
	"intercom.reopen_conversation":        nil,
	"intercom.reply_to_conversation":      []string{"conversationId", "adminId", "body"},
	"intercom.search_contacts":            []string{"query"},
	"intercom.search_tickets":             []string{"query"},
	"intercom.update_contact":             []string{"contactId"},
}

var intercomRoutes = map[string]IntercomRoute{
	"intercom.close_conversation": {
		Method: "POST",
		Path:   "/conversations/{conversationId}/parts",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		Body: []string{"body"},
		BodyMap: map[string]string{
			"admin_id": "adminId",
		},
		FixedBody: map[string]any{"message_type": "close", "type": "admin"},
	},
	"intercom.create_contact": {
		Method: "POST",
		Path:   "/contacts",
		BodyMap: map[string]string{
			"avatar":                   "avatar",
			"custom_attributes":        "customAttributes",
			"email":                    "email",
			"external_id":              "externalId",
			"last_seen_at":             "lastSeenAt",
			"name":                     "name",
			"owner_id":                 "ownerId",
			"phone":                    "phone",
			"role":                     "role",
			"signed_up_at":             "signedUpAt",
			"unsubscribed_from_emails": "unsubscribedFromEmails",
		},
	},
	"intercom.get_admin": {
		Method: "GET",
		Path:   "/admins/{adminId}",
		PathMap: map[string]string{
			"{adminId}": "adminId",
		},
	},
	"intercom.get_article": {
		Method: "GET",
		Path:   "/articles/{articleId}",
		PathMap: map[string]string{
			"{articleId}": "articleId",
		},
	},
	"intercom.get_company": {
		Method: "GET",
		Path:   "/companies",
		QueryMap: map[string]string{
			"company_id": "companyId",
			"name":       "name",
		},
	},
	"intercom.get_contact": {
		Method: "GET",
		Path:   "/contacts/{contactId}",
		PathMap: map[string]string{
			"{contactId}": "contactId",
		},
	},
	"intercom.get_contact_by_external_id": {
		Method: "GET",
		Path:   "/contacts/find_by_external_id/{externalId}",
		PathMap: map[string]string{
			"{externalId}": "externalId",
		},
	},
	"intercom.get_conversation": {
		Method: "GET",
		Path:   "/conversations/{conversationId}",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		QueryMap: map[string]string{
			"display_as": "displayAs",
		},
	},
	"intercom.get_counts": {
		Method: "GET",
		Path:   "/counts",
		Query:  []string{"type", "count"},
	},
	"intercom.get_current_admin": {
		Method: "GET",
		Path:   "/me",
	},
	"intercom.get_job_status": {
		Method: "GET",
		Path:   "/jobs/status/{jobId}",
		PathMap: map[string]string{
			"{jobId}": "jobId",
		},
	},
	"intercom.get_ticket": {
		Method: "GET",
		Path:   "/tickets/{ticketId}",
		PathMap: map[string]string{
			"{ticketId}": "ticketId",
		},
	},
	"intercom.list_admins": {
		Method: "GET",
		Path:   "/admins",
		QueryMap: map[string]string{
			"display_avatar": "displayAvatar",
		},
	},
	"intercom.list_articles": {
		Method: "GET",
		Path:   "/articles",
		QueryMap: map[string]string{
			"per_page":       "perPage",
			"starting_after": "startingAfter",
		},
	},
	"intercom.list_companies": {
		Method: "POST",
		Path:   "/companies/list",
		Query:  []string{"page", "order"},
		QueryMap: map[string]string{
			"per_page":       "perPage",
			"starting_after": "startingAfter",
		},
	},
	"intercom.list_contacts": {
		Method: "GET",
		Path:   "/contacts",
		QueryMap: map[string]string{
			"per_page":       "perPage",
			"starting_after": "startingAfter",
		},
	},
	"intercom.list_conversations": {
		Method: "GET",
		Path:   "/conversations",
		QueryMap: map[string]string{
			"per_page":       "perPage",
			"starting_after": "startingAfter",
		},
	},
	"intercom.list_events": {
		Method: "GET",
		Path:   "/events",
		Query:  []string{"email", "summary"},
		QueryMap: map[string]string{
			"intercom_user_id": "intercomUserId",
			"per_page":         "perPage",
			"user_id":          "userId",
		},
		FixedQuery: map[string]string{
			"type": "user",
		},
	},
	"intercom.list_tags": {
		Method: "GET",
		Path:   "/tags",
	},
	"intercom.reopen_conversation": {
		Method: "POST",
		Path:   "/conversations/{conversationId}/parts",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		BodyMap: map[string]string{
			"admin_id": "adminId",
		},
		FixedBody: map[string]any{"message_type": "open"},
	},
	"intercom.reply_to_conversation": {
		Method: "POST",
		Path:   "/conversations/{conversationId}/reply",
		PathMap: map[string]string{
			"{conversationId}": "conversationId",
		},
		Body: []string{"body", "attachmentUrls"},
		BodyMap: map[string]string{
			"admin_id":     "adminId",
			"message_type": "messageType",
		},
		FixedBody: map[string]any{"type": "admin"},
	},
	"intercom.search_contacts": {
		Method: "POST",
		Path:   "/contacts/search",
		Body:   []string{"query", "perPage", "startingAfter"},
	},
	"intercom.search_tickets": {
		Method: "POST",
		Path:   "/tickets/search",
		Body:   []string{"query", "perPage", "startingAfter"},
	},
	"intercom.update_contact": {
		Method: "PUT",
		Path:   "/contacts/{contactId}",
		PathMap: map[string]string{
			"{contactId}": "contactId",
		},
		BodyMap: map[string]string{
			"avatar":                   "avatar",
			"custom_attributes":        "customAttributes",
			"email":                    "email",
			"external_id":              "externalId",
			"last_seen_at":             "lastSeenAt",
			"name":                     "name",
			"owner_id":                 "ownerId",
			"phone":                    "phone",
			"role":                     "role",
			"signed_up_at":             "signedUpAt",
			"unsubscribed_from_emails": "unsubscribedFromEmails",
		},
	},
}

type IntercomExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIntercomExecutor() *IntercomExecutor {
	return &IntercomExecutor{client: http.DefaultClient, baseURL: intercomAPIBaseURL}
}

func (e *IntercomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := intercomRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Intercom")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range intercomRequiredFields[req.ActionID] {
		if err := intercomRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := intercomRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := intercomPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := intercomPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret, "Intercom-Version": "2.13"}
	if req.ActionID == "intercom.get_job_status" {
		headers["Intercom-Version"] = "2.15"
	}

	body, err := intercomBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(intercomStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Intercom"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Intercom"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func intercomBuildBody(input map[string]any, route IntercomRoute, secret string) (any, error) {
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

func intercomRequireField(input map[string]any, name string) error {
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

func intercomPathValue(input map[string]any, name string) (string, error) {
	if err := intercomRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func intercomStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
