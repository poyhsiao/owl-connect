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

const outlookAPIBaseURL = "https://graph.microsoft.com/v1.0"

type OutlookRoute struct {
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

var outlookRequiredFields = map[string][]string{
	"outlook.archive_message":         []string{"messageId"},
	"outlook.create_draft":            []string{"subject", "body"},
	"outlook.delete_message":          []string{"messageId"},
	"outlook.get_mailbox_settings":    nil,
	"outlook.get_message":             []string{"messageId"},
	"outlook.get_profile":             nil,
	"outlook.list_mail_folders":       nil,
	"outlook.list_messages":           nil,
	"outlook.move_message":            []string{"messageId", "destinationId"},
	"outlook.reply_email":             []string{"messageId"},
	"outlook.send_draft":              []string{"messageId"},
	"outlook.send_email":              []string{"subject", "body"},
	"outlook.set_message_read":        []string{"messageId", "isRead"},
	"outlook.update_draft":            []string{"messageId"},
	"outlook.update_mailbox_settings": nil,
}

var outlookRoutes = map[string]OutlookRoute{
	"outlook.archive_message": {
		Method: "POST",
		Path:   "/me/messages/{messageId}/move",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		FixedBody: map[string]any{"destinationId": "archive"},
	},
	"outlook.create_draft": {
		Method: "POST",
		Path:   "/me/messages",
		Body:   []string{"subject", "body", "toRecipients", "ccRecipients", "bccRecipients", "importance", "categories", "isHtml"},
	},
	"outlook.delete_message": {
		Method: "DELETE",
		Path:   "/me/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
	},
	"outlook.get_mailbox_settings": {
		Method: "GET",
		Path:   "/me/mailboxSettings",
	},
	"outlook.get_message": {
		Method: "GET",
		Path:   "/me/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Query: []string{"$select"},
	},
	"outlook.get_profile": {
		Method: "GET",
		Path:   "/me",
	},
	"outlook.list_mail_folders": {
		Method: "GET",
		Path:   "/me/mailFolders",
		Query:  []string{"$top", "$skip"},
	},
	"outlook.list_messages": {
		Method: "GET",
		Path:   "/me/messages",
		Query:  []string{"$top", "$skip", "$filter", "$select", "$orderby"},
	},
	"outlook.move_message": {
		Method: "POST",
		Path:   "/me/messages/{messageId}/move",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Body: []string{"destinationId"},
	},
	"outlook.reply_email": {
		Method: "POST",
		Path:   "/me/messages/{messageId}/reply",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Body: []string{"comment", "body", "isHtml"},
	},
	"outlook.send_draft": {
		Method: "POST",
		Path:   "/me/messages/{messageId}/send",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
	},
	"outlook.send_email": {
		Method: "POST",
		Path:   "/me/sendMail",
		Body:   []string{"subject", "body", "toRecipients", "ccRecipients", "bccRecipients", "importance", "categories", "isHtml", "saveToSentItems"},
	},
	"outlook.set_message_read": {
		Method: "PATCH",
		Path:   "/me/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Body: []string{"isRead"},
	},
	"outlook.update_draft": {
		Method: "PATCH",
		Path:   "/me/messages/{messageId}",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Body: []string{"subject", "body", "toRecipients", "ccRecipients", "bccRecipients", "importance", "categories", "isHtml"},
	},
	"outlook.update_mailbox_settings": {
		Method: "PATCH",
		Path:   "/me/mailboxSettings",
		Body:   []string{"workingHours", "timeZone", "language", "automaticRepliesSetting", "delegateMailboxAccess"},
	},
}

type OutlookExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOutlookExecutor() *OutlookExecutor {
	return &OutlookExecutor{client: http.DefaultClient, baseURL: outlookAPIBaseURL}
}

func (e *OutlookExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := outlookRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Outlook")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Outlook", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range outlookRequiredFields[req.ActionID] {
		if err := outlookRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := outlookRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := outlookPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := outlookPathValue(input, key)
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

	body, err := outlookBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Outlook"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Outlook"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Outlook"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func outlookBuildBody(input map[string]any, route OutlookRoute) (any, error) {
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

func outlookRequireField(input map[string]any, name string) error {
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

func outlookPathValue(input map[string]any, name string) (string, error) {
	if err := outlookRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
