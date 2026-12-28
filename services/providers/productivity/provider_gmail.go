package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gmailAPIBaseURL = "https://gmail.googleapis.com/gmail/v1"

type GmailRoute struct {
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

var gmailRequiredFields = map[string][]string{
	"gmail.add_label_to_email":          []string{"messageId"},
	"gmail.batch_modify_messages":       []string{"messageIds"},
	"gmail.create_draft":                []string{"to", "subject", "body"},
	"gmail.create_email_draft":          nil,
	"gmail.create_filter":               []string{"criteria", "action"},
	"gmail.create_label":                []string{"name"},
	"gmail.delete_draft":                []string{"draftId"},
	"gmail.delete_filter":               []string{"filterId"},
	"gmail.delete_label":                []string{"labelId"},
	"gmail.download_attachment":         []string{"messageId", "attachmentId"},
	"gmail.fetch_emails":                nil,
	"gmail.fetch_message_by_message_id": []string{"messageId"},
	"gmail.fetch_message_by_thread_id":  []string{"threadId"},
	"gmail.get_auto_forwarding":         nil,
	"gmail.get_draft":                   []string{"draftId"},
	"gmail.get_filter":                  []string{"filterId"},
	"gmail.get_label":                   []string{"labelId"},
	"gmail.get_language_settings":       nil,
	"gmail.get_message":                 []string{"messageId"},
	"gmail.get_profile":                 nil,
	"gmail.get_vacation_settings":       nil,
	"gmail.list_drafts":                 nil,
	"gmail.list_filters":                nil,
	"gmail.list_forwarding_addresses":   nil,
	"gmail.list_history":                []string{"startHistoryId"},
	"gmail.list_labels":                 nil,
	"gmail.list_threads":                nil,
	"gmail.modify_thread_labels":        []string{"threadId"},
	"gmail.move_thread_to_trash":        []string{"threadId"},
	"gmail.move_to_trash":               []string{"messageId"},
	"gmail.patch_label":                 []string{"labelId"},
	"gmail.reply_email":                 []string{"threadId", "messageId", "body"},
	"gmail.reply_to_thread":             []string{"threadId"},
	"gmail.search_threads":              []string{"query"},
	"gmail.send_draft":                  []string{"draftId"},
	"gmail.send_email":                  nil,
	"gmail.settings_get_imap":           nil,
	"gmail.settings_get_pop":            nil,
	"gmail.stop_watch":                  nil,
	"gmail.untrash_message":             []string{"messageId"},
	"gmail.untrash_thread":              []string{"threadId"},
	"gmail.update_draft":                []string{"draftId"},
	"gmail.update_imap_settings":        nil,
	"gmail.update_label":                []string{"labelId"},
	"gmail.update_language_settings":    []string{"displayLanguage"},
	"gmail.update_pop_settings":         nil,
	"gmail.update_vacation_settings":    nil,
}

var gmailRoutes = map[string]GmailRoute{
	"gmail.add_label_to_email": {
		Method: "POST",
		Path:   "/users/{userId}/messages/{messageId}/modify",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Body: []string{"addLabelIds", "removeLabelIds"},
	},
	"gmail.batch_modify_messages": {
		Method: "POST",
		Path:   "/users/{userId}/messages/batchModify",
		Body:   []string{"messageIds", "addLabelIds", "removeLabelIds"},
	},
	"gmail.create_draft": {
		Method: "POST",
		Path:   "/users/{userId}/drafts",
		Body:   []string{"to", "subject", "body", "cc", "isHtml", "attachments"},
	},
	"gmail.create_email_draft": {
		Method: "POST",
		Path:   "/users/{userId}/drafts",
		Body:   []string{"recipientEmail", "to", "extraRecipients", "cc", "bcc", "subject", "body", "messageBody", "isHtml", "attachments", "fromEmail", "threadId", "replyToMessageId"},
	},
	"gmail.create_filter": {
		Method: "POST",
		Path:   "/users/{userId}/settings/filters",
		Body:   []string{"criteria", "action"},
	},
	"gmail.create_label": {
		Method: "POST",
		Path:   "/users/{userId}/labels",
		Body:   []string{"name", "labelListVisibility", "messageListVisibility", "color"},
	},
	"gmail.delete_draft": {
		Method: "DELETE",
		Path:   "/users/{userId}/drafts/{draftId}",
		PathMap: map[string]string{
			"{draftId}": "draftId",
		},
	},
	"gmail.delete_filter": {
		Method: "DELETE",
		Path:   "/users/{userId}/settings/filters/{filterId}",
		PathMap: map[string]string{
			"{filterId}": "filterId",
		},
	},
	"gmail.delete_label": {
		Method: "DELETE",
		Path:   "/users/{userId}/labels/{labelId}",
		PathMap: map[string]string{
			"{labelId}": "labelId",
		},
	},
	"gmail.download_attachment": {
		Method: "GET",
		Path:   "/users/{userId}/messages/{messageId}/attachments/{attachmentId}",
		PathMap: map[string]string{
			"{attachmentId}": "attachmentId",
			"{messageId}":    "messageId",
		},
	},
	"gmail.fetch_emails": {
		Method: "GET",
		Path:   "/users/{userId}/messages",
		Query:  []string{"q", "labelIds", "includeSpamTrash", "maxResults", "pageToken"},
	},
	"gmail.fetch_message_by_message_id": {
		Method: "GET",
		Path:   "/users/{userId}/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Query: []string{"format"},
	},
	"gmail.fetch_message_by_thread_id": {
		Method: "GET",
		Path:   "/users/{userId}/threads/{threadId}",
		PathMap: map[string]string{
			"{threadId}": "threadId",
		},
	},
	"gmail.get_auto_forwarding": {
		Method: "GET",
		Path:   "/users/{userId}/settings/autoForwarding",
	},
	"gmail.get_draft": {
		Method: "GET",
		Path:   "/users/{userId}/drafts/{draftId}",
		PathMap: map[string]string{
			"{draftId}": "draftId",
		},
		Query: []string{"format"},
	},
	"gmail.get_filter": {
		Method: "GET",
		Path:   "/users/{userId}/settings/filters/{filterId}",
		PathMap: map[string]string{
			"{filterId}": "filterId",
		},
	},
	"gmail.get_label": {
		Method: "GET",
		Path:   "/users/{userId}/labels/{labelId}",
		PathMap: map[string]string{
			"{labelId}": "labelId",
		},
	},
	"gmail.get_language_settings": {
		Method: "GET",
		Path:   "/users/{userId}/settings/language",
	},
	"gmail.get_message": {
		Method: "GET",
		Path:   "/users/{userId}/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Query: []string{"format"},
	},
	"gmail.get_profile": {
		Method: "GET",
		Path:   "/users/{userId}/profile",
	},
	"gmail.get_vacation_settings": {
		Method: "GET",
		Path:   "/users/{userId}/settings/vacation",
	},
	"gmail.list_drafts": {
		Method: "GET",
		Path:   "/users/{userId}/drafts",
		Query:  []string{"verbose", "maxResults", "pageToken"},
	},
	"gmail.list_filters": {
		Method: "GET",
		Path:   "/users/{userId}/settings/filters",
	},
	"gmail.list_forwarding_addresses": {
		Method: "GET",
		Path:   "/users/{userId}/settings/forwardingAddresses",
	},
	"gmail.list_history": {
		Method: "GET",
		Path:   "/users/{userId}/history",
		Query:  []string{"startHistoryId", "pageToken", "maxResults", "labelId", "historyTypes"},
	},
	"gmail.list_labels": {
		Method: "GET",
		Path:   "/users/{userId}/labels",
	},
	"gmail.list_threads": {
		Method: "GET",
		Path:   "/users/{userId}/threads",
		Query:  []string{"q", "verbose", "maxResults", "pageToken"},
	},
	"gmail.modify_thread_labels": {
		Method: "POST",
		Path:   "/users/{userId}/threads/{threadId}/modify",
		PathMap: map[string]string{
			"{threadId}": "threadId",
		},
		Body: []string{"addLabelIds", "removeLabelIds"},
	},
	"gmail.move_thread_to_trash": {
		Method: "POST",
		Path:   "/users/{userId}/threads/{threadId}/trash",
		PathMap: map[string]string{
			"{threadId}": "threadId",
		},
	},
	"gmail.move_to_trash": {
		Method: "POST",
		Path:   "/users/{userId}/messages/{messageId}/trash",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
	},
	"gmail.patch_label": {
		Method: "PATCH",
		Path:   "/users/{userId}/labels/{labelId}",
		PathMap: map[string]string{
			"{labelId}": "labelId",
		},
		Body: []string{"name", "labelListVisibility", "messageListVisibility", "color"},
	},
	"gmail.reply_email": {
		Method: "POST",
		Path:   "/users/{userId}/messages/send",
		Body:   []string{"threadId", "messageId", "to", "body", "isHtml", "attachments"},
	},
	"gmail.reply_to_thread": {
		Method: "POST",
		Path:   "/users/{userId}/messages/send",
		Body:   []string{"threadId", "recipientEmail", "to", "extraRecipients", "cc", "bcc", "subject", "body", "messageBody", "isHtml", "attachments", "fromEmail"},
	},
	"gmail.search_threads": {
		Method: "GET",
		Path:   "/users/{userId}/threads",
		Query:  []string{"q", "verbose", "maxResults", "pageToken"},
	},
	"gmail.send_draft": {
		Method: "POST",
		Path:   "/users/{userId}/drafts/send",
		Body:   []string{"draftId"},
	},
	"gmail.send_email": {
		Method: "POST",
		Path:   "/users/{userId}/messages/send",
		Body:   []string{"recipientEmail", "to", "extraRecipients", "cc", "bcc", "subject", "body", "messageBody", "isHtml", "attachments", "fromEmail"},
	},
	"gmail.settings_get_imap": {
		Method: "GET",
		Path:   "/users/{userId}/settings/imap",
	},
	"gmail.settings_get_pop": {
		Method: "GET",
		Path:   "/users/{userId}/settings/pop",
	},
	"gmail.stop_watch": {
		Method: "POST",
		Path:   "/users/{userId}/stop",
	},
	"gmail.untrash_message": {
		Method: "POST",
		Path:   "/users/{userId}/messages/{messageId}/untrash",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
	},
	"gmail.untrash_thread": {
		Method: "POST",
		Path:   "/users/{userId}/threads/{threadId}/untrash",
		PathMap: map[string]string{
			"{threadId}": "threadId",
		},
	},
	"gmail.update_draft": {
		Method: "PUT",
		Path:   "/users/{userId}/drafts/{draftId}",
		PathMap: map[string]string{
			"{draftId}": "draftId",
		},
		Body: []string{"recipientEmail", "to", "extraRecipients", "cc", "bcc", "subject", "body", "messageBody", "isHtml", "attachments", "fromEmail", "threadId", "replyToMessageId"},
	},
	"gmail.update_imap_settings": {
		Method: "PUT",
		Path:   "/users/{userId}/settings/imap",
		Body:   []string{"enabled", "autoExpunge", "expungeBehavior", "maxFolderSize"},
	},
	"gmail.update_label": {
		Method: "PUT",
		Path:   "/users/{userId}/labels/{labelId}",
		PathMap: map[string]string{
			"{labelId}": "labelId",
		},
		Body: []string{"name", "labelListVisibility", "messageListVisibility", "color"},
	},
	"gmail.update_language_settings": {
		Method: "PUT",
		Path:   "/users/{userId}/settings/language",
		Body:   []string{"displayLanguage"},
	},
	"gmail.update_pop_settings": {
		Method: "PUT",
		Path:   "/users/{userId}/settings/pop",
		Body:   []string{"accessWindow", "disposition"},
	},
	"gmail.update_vacation_settings": {
		Method: "PUT",
		Path:   "/users/{userId}/settings/vacation",
		Body:   []string{"enableAutoReply", "responseSubject", "responseBodyPlainText", "responseBodyHtml", "restrictToContacts", "restrictToDomain", "startTime", "endTime"},
	},
}

type GmailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGmailExecutor() *GmailExecutor {
	return &GmailExecutor{client: http.DefaultClient, baseURL: gmailAPIBaseURL}
}

func (e *GmailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := gmailRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Gmail")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range gmailRequiredFields[req.ActionID] {
		if err := gmailRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := gmailRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	uid := providers.ProviderOptionalString(input, "userId")
	if uid == "" {
		uid = "me"
	}
	path = strings.ReplaceAll(path, "{userId}", providers.JSEncode(uid))

	for _, key := range route.PathKeys {
		value, err := gmailPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := gmailPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := gmailBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(gmailStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Gmail"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Gmail"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func gmailBuildBody(input map[string]any, route GmailRoute, secret string) (any, error) {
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

func gmailRequireField(input map[string]any, name string) error {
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

func gmailPathValue(input map[string]any, name string) (string, error) {
	if err := gmailRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func gmailStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
