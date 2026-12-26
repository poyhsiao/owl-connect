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

const sendgridAPIBaseURL = "https://api.sendgrid.com"

type sendgridExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSendgridExecutor() *sendgridExecutor {
	return &sendgridExecutor{client: http.DefaultClient, baseURL: sendgridAPIBaseURL}
}

func (e *sendgridExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sendgrid.")
	var credential struct {
		APIKey   string         `json:"apiKey"`
		BaseURL  string         `json:"baseUrl"`
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SendGrid Connection credential needs an apiKey.")
	}
	secret := credential.APIKey
	baseURL := e.baseURL
	if strings.TrimSpace(credential.BaseURL) != "" {
		parsed, err := url.Parse(strings.TrimSpace(credential.BaseURL))
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SendGrid baseUrl is invalid.")
		}
		baseURL = parsed.Scheme + "://" + parsed.Host
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	var responseHeader http.Header
	switch action {
	case "get_account_info":
		path = "/v3/user/account"
	case "get_user_scopes":
		path = "/v3/scopes"
	case "list_transactional_templates":
		path = "/v3/templates"
		query.Set("page_size", "20")
		if value, ok := providers.ProviderInteger(input["pageSize"]); ok {
			query.Set("page_size", providers.ProviderStringValue(value))
		}
		if value := providers.ProviderOptionalString(input, "pageToken"); value != "" {
			query.Set("page_token", value)
		}
		if value := providers.ProviderOptionalString(input, "generations"); value != "" {
			query.Set("generations", value)
		}
	case "send_email":
		method = http.MethodPost
		path = "/v3/mail/send"
		body = sendgridMailBody(input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "Bearer " + secret, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	message := sendgridErrorMessage(raw)
	if action == "send_email" {
		if status == http.StatusAccepted {
			return map[string]any{"accepted": true, "messageId": responseHeader.Get("x-message-id")}, nil
		}
		if message == "" {
			message = "SendGrid request failed."
		}
		return nil, providers.ProviderRedactError(sendgridStatusError(status, message), secret)
	}
	if status < 200 || status >= 300 {
		if message == "" {
			message = "SendGrid request failed."
		}
		return nil, providers.ProviderRedactError(sendgridStatusError(status, message), secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, ok := payload.(map[string]any)
	if parseErr != nil || !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "SendGrid returned an invalid JSON response."), secret)
	}
	switch action {
	case "get_account_info":
		reputation, _ := record["reputation"].(float64)
		return map[string]any{"accountType": providers.ProviderStringOrEmpty(record["type"]), "reputation": reputation}, nil
	case "get_user_scopes":
		scopes, _ := record["scopes"].([]any)
		if scopes == nil {
			scopes = []any{}
		}
		return map[string]any{"scopes": scopes}, nil
	case "list_transactional_templates":
		metadata, _ := record["_metadata"].(map[string]any)
		items, _ := record["result"].([]any)
		templates := make([]any, 0, len(items))
		for _, item := range items {
			if entry, ok := item.(map[string]any); ok {
				templates = append(templates, sendgridNormalizeTemplate(entry))
			}
		}
		count, _ := providers.ProviderInteger(metadata["count"])
		return map[string]any{
			"templates":         templates,
			"count":             count,
			"nextPageToken":     sendgridPageToken(metadata["next"]),
			"previousPageToken": sendgridPageToken(metadata["prev"]),
		}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func sendgridMailBody(input map[string]any) map[string]any {
	personalization := map[string]any{}
	if to := sendgridRecipients(input["to"]); len(to) > 0 {
		personalization["to"] = to
	}
	if cc := sendgridRecipients(input["cc"]); len(cc) > 0 {
		personalization["cc"] = cc
	}
	if bcc := sendgridRecipients(input["bcc"]); len(bcc) > 0 {
		personalization["bcc"] = bcc
	}
	if data, ok := input["dynamicTemplateData"].(map[string]any); ok {
		personalization["dynamic_template_data"] = data
	}
	body := map[string]any{"personalizations": []any{personalization}}
	if from, ok := input["from"].(map[string]any); ok {
		body["from"] = sendgridAddress(from)
	}
	if replyTo := sendgridOptionalAddress(input["replyTo"]); replyTo != nil {
		body["reply_to"] = replyTo
	}
	if subject := providers.ProviderOptionalString(input, "subject"); subject != "" {
		body["subject"] = subject
	}
	content := make([]any, 0, 2)
	if text, ok := input["textContent"].(string); ok {
		content = append(content, map[string]any{"type": "text/plain", "value": text})
	}
	if html, ok := input["htmlContent"].(string); ok {
		content = append(content, map[string]any{"type": "text/html", "value": html})
	}
	if len(content) > 0 {
		body["content"] = content
	}
	if templateID := providers.ProviderOptionalString(input, "templateId"); templateID != "" {
		body["template_id"] = templateID
	}
	if categories, ok := input["categories"].([]any); ok {
		clean := make([]any, 0, len(categories))
		for _, item := range categories {
			if text, ok := item.(string); ok && text != "" {
				clean = append(clean, text)
			}
		}
		if len(clean) > 0 {
			body["categories"] = clean
		}
	}
	if args, ok := input["customArgs"].(map[string]any); ok {
		clean := map[string]any{}
		for key, value := range args {
			if text, ok := value.(string); ok {
				clean[key] = text
			}
		}
		if len(clean) > 0 {
			body["custom_args"] = clean
		}
	}
	if sendAt, ok := providers.ProviderInteger(input["sendAt"]); ok {
		body["send_at"] = sendAt
	}
	if attachments := sendgridAttachments(input["attachments"]); len(attachments) > 0 {
		body["attachments"] = attachments
	}
	return body
}

func sendgridRecipients(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry := sendgridAddress(record)
		if entry["email"] != nil {
			out = append(out, entry)
		}
	}
	return out
}

func sendgridAddress(record map[string]any) map[string]any {
	out := map[string]any{}
	if email := providers.ProviderStringOrEmpty(record["email"]); email != "" {
		out["email"] = email
	}
	if name := providers.ProviderStringOrEmpty(record["name"]); name != "" {
		out["name"] = name
	}
	return out
}

func sendgridOptionalAddress(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	entry := sendgridAddress(record)
	if entry["email"] == nil {
		return nil
	}
	return entry
}

func sendgridAttachments(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		content := providers.ProviderStringOrEmpty(record["contentBase64"])
		filename := providers.ProviderStringOrEmpty(record["filename"])
		if content == "" || filename == "" {
			continue
		}
		entry := map[string]any{"content": content, "filename": filename}
		if text := providers.ProviderStringOrEmpty(record["type"]); text != "" {
			entry["type"] = text
		}
		if text := providers.ProviderStringOrEmpty(record["disposition"]); text != "" {
			entry["disposition"] = text
		}
		if text := providers.ProviderStringOrEmpty(record["contentId"]); text != "" {
			entry["content_id"] = text
		}
		out = append(out, entry)
	}
	return out
}

func sendgridNormalizeTemplate(template map[string]any) map[string]any {
	generation := "legacy"
	if providers.ProviderStringOrEmpty(template["generation"]) == "dynamic" {
		generation = "dynamic"
	}
	versions := make([]any, 0)
	if items, ok := template["versions"].([]any); ok {
		for _, item := range items {
			version, ok := item.(map[string]any)
			if !ok {
				continue
			}
			entry := map[string]any{"id": "", "name": "", "active": 0}
			if text := providers.ProviderStringOrEmpty(version["id"]); text != "" {
				entry["id"] = text
			}
			if text := providers.ProviderStringOrEmpty(version["name"]); text != "" {
				entry["name"] = text
			}
			if active, ok := providers.ProviderInteger(version["active"]); ok {
				entry["active"] = active
			}
			editor := providers.ProviderStringOrEmpty(version["editor"])
			if editor == "code" || editor == "design" {
				entry["editor"] = editor
			}
			for _, spec := range []struct{ src, dst string }{
				{"subject", "subject"}, {"test_data", "testData"}, {"updated_at", "updatedAt"},
				{"template_id", "templateId"}, {"html_content", "htmlContent"},
				{"plain_content", "plainContent"}, {"thumbnail_url", "thumbnailUrl"},
			} {
				if text := providers.ProviderStringOrEmpty(version[spec.src]); text != "" {
					entry[spec.dst] = text
				}
			}
			if flag, ok := version["generate_plain_content"].(bool); ok {
				entry["generatePlainContent"] = flag
			}
			versions = append(versions, entry)
		}
	}
	out := map[string]any{"id": "", "name": "", "generation": generation, "updatedAt": "", "versions": versions}
	if text := providers.ProviderStringOrEmpty(template["id"]); text != "" {
		out["id"] = text
	}
	if text := providers.ProviderStringOrEmpty(template["name"]); text != "" {
		out["name"] = text
	}
	if text := providers.ProviderStringOrEmpty(template["updated_at"]); text != "" {
		out["updatedAt"] = text
	}
	return out
}

func sendgridPageToken(value any) any {
	raw := providers.ProviderStringOrEmpty(value)
	if raw == "" {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	return providers.ProviderNullableString(parsed.Query().Get("page_token"))
}

func sendgridErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		text := strings.TrimSpace(string(raw))
		if text != "" {
			return text
		}
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if entry, ok := item.(map[string]any); ok {
				if message := providers.ProviderStringOrEmpty(entry["message"]); message != "" {
					return message
				}
			}
		}
	}
	if message := providers.ProviderStringOrEmpty(record["message"]); message != "" {
		return message
	}
	return providers.ProviderStringOrEmpty(record["error"])
}

func sendgridStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
