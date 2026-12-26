package comms

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const superchatAPIBaseURL = "https://api.superchat.com/v1.0"

type superchatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSuperchatExecutor() *superchatExecutor {
	return &superchatExecutor{client: http.DefaultClient, baseURL: superchatAPIBaseURL}
}

func (e *superchatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Superchat", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "superchat.get_me":
		path = "/me"
	case "superchat.list_channels":
		path = "/channels"
		superchatCursorQuery(query, input)
	case "superchat.get_channel":
		id, err := providers.ProviderInputString(input, "channel_id")
		if err != nil {
			return nil, err
		}
		path = "/channels/" + providers.JSEncode(id)
	case "superchat.list_contacts":
		path = "/contacts"
		superchatCursorQuery(query, input)
	case "superchat.create_contact":
		method, path, body = http.MethodPost, "/contacts", superchatContactBody(input)
	case "superchat.get_contact":
		id, err := providers.ProviderInputString(input, "contact_id")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(id)
	case "superchat.update_contact":
		id, err := providers.ProviderInputString(input, "contact_id")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPatch, "/contacts/"+providers.JSEncode(id), superchatContactBody(input)
	case "superchat.search_contacts":
		field, err := providers.ProviderInputString(input, "field")
		if err != nil {
			return nil, err
		}
		value, err := providers.ProviderInputString(input, "value")
		if err != nil {
			return nil, err
		}
		term := map[string]any{"field": field, "operator": "=", "value": value}
		if field == "custom_attribute" {
			identifier, err := providers.ProviderInputString(input, "identifier")
			if err != nil {
				return nil, err
			}
			term["identifier"] = identifier
		}
		method, path = http.MethodPost, "/contacts/search"
		body = map[string]any{"query": map[string]any{"value": []any{term}}}
	case "superchat.send_text_message":
		text, err := providers.ProviderInputString(input, "body")
		if err != nil {
			return nil, err
		}
		sender, err := superchatSender(input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/messages"
		body = map[string]any{
			"to":      superchatRecipients(input),
			"from":    sender,
			"content": map[string]any{"type": "text", "body": text},
		}
	case "superchat.send_email_message":
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		sender, err := superchatSender(input)
		if err != nil {
			return nil, err
		}
		content := providers.ProviderPickMap(input, "subject", "html")
		content["type"] = "email"
		content["text"] = text
		method, path = http.MethodPost, "/messages"
		message := map[string]any{
			"to":      superchatRecipients(input),
			"from":    sender,
			"content": content,
		}
		if inReplyTo := providers.ProviderOptionalString(input, "in_reply_to"); inReplyTo != "" {
			message["in_reply_to"] = inReplyTo
		}
		body = message
	case "superchat.send_whatsapp_template_message":
		templateID, err := providers.ProviderInputString(input, "template_id")
		if err != nil {
			return nil, err
		}
		sender, err := superchatSender(input)
		if err != nil {
			return nil, err
		}
		variables := []any{}
		if list, ok, err := providers.ProviderOptionalList(input, "variables"); err != nil {
			return nil, err
		} else if ok {
			variables = list
		}
		method, path = http.MethodPost, "/messages"
		body = map[string]any{
			"to":   superchatRecipients(input),
			"from": sender,
			"content": map[string]any{
				"type":        "whats_app_template",
				"template_id": templateID,
				"variables":   variables,
			},
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	callURL := e.baseURL + path
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: callURL, Headers: headers, Body: body,
	}, "Superchat", secret, true)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Superchat response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "superchat.get_me":
		return map[string]any{"profile": payload}, nil
	case "superchat.get_channel":
		return map[string]any{"channel": payload}, nil
	case "superchat.get_contact", "superchat.create_contact", "superchat.update_contact":
		return map[string]any{"contact": payload}, nil
	case "superchat.list_channels", "superchat.list_contacts", "superchat.search_contacts":
		results, _ := payload["results"].([]any)
		if results == nil {
			results = []any{}
		}
		pagination, ok := payload["pagination"].(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Superchat response is missing pagination."), secret)
		}
		key := "contacts"
		if req.ActionID == "superchat.list_channels" {
			key = "channels"
		}
		return map[string]any{key: results, "pagination": pagination}, nil
	default:
		return map[string]any{"message": payload}, nil
	}
}

func superchatCursorQuery(query url.Values, input map[string]any) {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", providers.ProviderQueryString(limit))
	}
	if after := providers.ProviderOptionalString(input, "after"); after != "" {
		query.Set("after", after)
	}
	if before := providers.ProviderOptionalString(input, "before"); before != "" {
		query.Set("before", before)
	}
}

func superchatContactBody(input map[string]any) map[string]any {
	body := providers.ProviderPickMap(input, "first_name", "last_name", "gender")
	if handles, ok, err := providers.ProviderOptionalList(input, "handles"); err == nil && ok {
		body["handles"] = handles
	}
	if attributes, ok, err := providers.ProviderOptionalList(input, "custom_attributes"); err == nil && ok {
		body["custom_attributes"] = attributes
	}
	return body
}

func superchatRecipients(input map[string]any) []any {
	return []any{map[string]any{"identifier": input["identifier"]}}
}

func superchatSender(input map[string]any) (map[string]any, error) {
	if _, err := providers.ProviderInputString(input, "identifier"); err != nil {
		return nil, err
	}
	channelID, err := providers.ProviderInputString(input, "channel_id")
	if err != nil {
		return nil, err
	}
	sender := map[string]any{"channel_id": channelID}
	if name := providers.ProviderOptionalString(input, "from_name"); name != "" {
		sender["name"] = name
	}
	return sender, nil
}
