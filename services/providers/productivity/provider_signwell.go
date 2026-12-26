package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const signwellAPIBaseURL = "https://www.signwell.com"

type signwellExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSignwellExecutor() *signwellExecutor {
	return &signwellExecutor{client: http.DefaultClient, baseURL: signwellAPIBaseURL}
}

var signwellCreateFields = []string{
	"test_mode", "template_id", "template_ids", "name", "subject", "message", "recipients",
	"exclude_placeholders", "draft", "with_signature_page", "expires_in", "reminders",
	"apply_signing_order", "api_application_id", "embedded_signing", "embedded_signing_notifications",
	"text_tags", "custom_requester_name", "custom_requester_email", "redirect_url",
	"allow_decline", "allow_reassign", "decline_redirect_url", "language", "metadata",
	"template_fields", "files", "fields", "attachment_requests", "copied_contacts", "labels",
	"checkbox_groups",
}

var signwellSendFields = []string{
	"test_mode", "name", "subject", "message", "expires_in", "reminders", "apply_signing_order",
	"api_application_id", "embedded_signing", "embedded_signing_notifications", "custom_requester_name",
	"custom_requester_email", "redirect_url", "allow_decline", "allow_reassign", "decline_redirect_url",
	"metadata", "labels", "checkbox_groups",
}

func (e *signwellExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "SignWell")
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"accept":     "application/json",
		"x-api-key":  secret,
		"user-agent": providers.ProviderUserAgent,
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "signwell.get_me":
		method, path = http.MethodGet, "/api/v1/me"
	case "signwell.get_template":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/v1/document_templates/"+providers.JSEncode(id)
	case "signwell.create_document_from_template":
		fields, err := signwellBody(req.Input, signwellCreateFields)
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/api/v1/document_templates/documents", fields
	case "signwell.get_document":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/v1/documents/"+providers.JSEncode(id)
	case "signwell.send_document":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		fields, err := signwellBody(req.Input, signwellSendFields)
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/api/v1/documents/"+providers.JSEncode(id)+"/send", fields
	case "signwell.send_document_reminder":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		fields := providers.ProviderPickMap(req.Input, "recipients")
		method, path, body = http.MethodPost, "/api/v1/documents/"+providers.JSEncode(id)+"/remind", fields
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers, Body: body}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, signwellUpstreamError(raw, status, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, ok := value.(map[string]any)
	if !ok {
		if value == nil {
			return map[string]any{}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "SignWell returned an invalid payload.")
	}
	if _, exists := object["template_ids"]; !exists {
		object["template_ids"] = []any{}
	}
	return object, nil
}

func signwellUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		var envelope map[string]any
		if json.Unmarshal(raw, &envelope) == nil {
			if meta, ok := envelope["meta"].(map[string]any); ok {
				message, _ = meta["message"].(string)
				if message == "" {
					if items, ok := meta["messages"].([]any); ok {
						for _, item := range items {
							if text, ok := item.(string); ok && text != "" {
								message = text
								break
							}
						}
					}
				}
			}
			if message == "" {
				if items, ok := envelope["errors"].([]any); ok {
					for _, item := range items {
						if text, ok := item.(string); ok && text != "" {
							message = text
							break
						}
					}
				}
			}
		}
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func signwellBody(input map[string]any, fields []string) (map[string]any, error) {
	if _, _, err := providers.ProviderOptionalInt(input, "expires_in"); err != nil {
		return nil, err
	}
	body := providers.ProviderPickMap(input, fields...)
	for _, key := range []string{"template_ids", "exclude_placeholders"} {
		if items, ok, err := providers.ProviderStringList(input, key); err != nil {
			return nil, err
		} else if ok && len(items) > 0 {
			body[key] = items
		} else {
			delete(body, key)
		}
	}
	return body, nil
}
