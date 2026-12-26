package comms

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const resendBaseURL = "https://api.resend.com"

type resendExecutor struct {
	client  *http.Client
	baseURL string
}

func NewResendExecutor() *resendExecutor {
	return &resendExecutor{client: http.DefaultClient, baseURL: resendBaseURL}
}

func (e *resendExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID == "resend.send_batch_emails" {
		return e.sendBatchEmails(ctx, req)
	}
	spec := providers.RESTSpec{
		Label:   "Resend",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "resend.send_email":
				for _, key := range []string{"from", "to", "subject"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
				if _, hasHTML := input["html"]; !hasHTML {
					if _, hasText := input["text"]; !hasText {
						return contract.Errorf(contract.ErrInvalidInput, "at least one email body field is required.")
					}
				}
			case "resend.update_scheduled_email":
				if _, err := providers.ProviderInputString(input, "scheduledAt"); err != nil {
					return err
				}
			}
			if strings.Contains(action, "_email_") || strings.Contains(action, "scheduled_email") {
				if _, err := providers.ProviderInputString(input, "emailId"); err != nil {
					return err
				}
			}
			if strings.HasSuffix(action, "_attachment") {
				if _, err := providers.ProviderInputString(input, "attachmentId"); err != nil {
					return err
				}
			}
			if resendIsListAction(action) {
				_, hasAfter := input["after"]
				_, hasBefore := input["before"]
				if hasAfter && hasBefore {
					return contract.Errorf(contract.ErrInvalidInput, "after and before cannot be used together.")
				}
				if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
					return err
				} else if ok && (value < 1 || value > 100) {
					return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
				}
			}

			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action == "resend.update_scheduled_email" {
				out := map[string]any{}
				for key, value := range input {
					out[key] = value
				}
				out["scheduled_at"] = input["scheduledAt"]
				return out, nil
			}
			if resendIsListAction(action) {
				out := map[string]any{}
				for key, value := range input {
					out[key] = value
				}
				if value, ok, _ := providers.ProviderOptionalInt(input, "limit"); ok {
					out["limit"] = strconv.Itoa(value)
				}

				return out, nil
			}

			return input, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Resend response must be an object.")
			}
			switch action {
			case "resend.send_email", "resend.update_scheduled_email", "resend.cancel_scheduled_email":
				id, _ := record["id"].(string)
				if id == "" {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Resend response did not include id.")
				}
				return map[string]any{"emailId": id}, nil
			case "resend.list_sent_emails", "resend.list_received_emails":
				data, ok := record["data"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Resend email list did not include data.")
				}
				hasMore, _ := record["has_more"].(bool)
				emails := make([]any, 0, len(data))
				for _, item := range data {
					email, ok := item.(map[string]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Resend email entry must be an object.")
					}
					emails = append(emails, resendNormalizeEmail(email, action == "resend.list_received_emails"))
				}
				return map[string]any{"hasMore": hasMore, "emails": emails}, nil
			case "resend.get_sent_email", "resend.get_received_email":
				return map[string]any{"email": resendNormalizeEmail(record, action == "resend.get_received_email")}, nil
			case "resend.list_sent_email_attachments", "resend.list_received_email_attachments":
				data, ok := record["data"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Resend attachment list did not include data.")
				}
				hasMore, _ := record["has_more"].(bool)
				attachments := make([]any, 0, len(data))
				for _, item := range data {
					attachment, ok := item.(map[string]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Resend attachment entry must be an object.")
					}
					attachments = append(attachments, resendNormalizeAttachment(attachment))
				}
				return map[string]any{"hasMore": hasMore, "attachments": attachments}, nil
			default:
				return map[string]any{"attachment": resendNormalizeAttachment(record)}, nil
			}
		},
		Routes: map[string]providers.RESTRoute{
			"resend.send_email":                      {Method: http.MethodPost, Path: "/emails", Required: []string{"from", "to", "subject"}, Body: []string{"from", "to", "subject", "html", "text"}},
			"resend.list_sent_emails":                {Path: "/emails", Query: []string{"limit", "after", "before"}},
			"resend.get_sent_email":                  {Path: "/emails/{emailId}", PathParams: map[string]string{"emailId": "emailId"}},
			"resend.update_scheduled_email":          {Method: http.MethodPatch, Path: "/emails/{emailId}", PathParams: map[string]string{"emailId": "emailId"}, Body: []string{"scheduled_at"}},
			"resend.cancel_scheduled_email":          {Method: http.MethodPost, Path: "/emails/{emailId}/cancel", PathParams: map[string]string{"emailId": "emailId"}},
			"resend.list_sent_email_attachments":     {Path: "/emails/{emailId}/attachments", PathParams: map[string]string{"emailId": "emailId"}, Query: []string{"limit", "after", "before"}},
			"resend.get_sent_email_attachment":       {Path: "/emails/{emailId}/attachments/{attachmentId}", PathParams: map[string]string{"emailId": "emailId", "attachmentId": "attachmentId"}},
			"resend.list_received_emails":            {Path: "/emails/receiving", Query: []string{"limit", "after", "before"}},
			"resend.get_received_email":              {Path: "/emails/receiving/{emailId}", PathParams: map[string]string{"emailId": "emailId"}},
			"resend.list_received_email_attachments": {Path: "/emails/receiving/{emailId}/attachments", PathParams: map[string]string{"emailId": "emailId"}, Query: []string{"limit", "after", "before"}},
			"resend.get_received_email_attachment":   {Path: "/emails/receiving/{emailId}/attachments/{attachmentId}", PathParams: map[string]string{"emailId": "emailId", "attachmentId": "attachmentId"}},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func (e *resendExecutor) sendBatchEmails(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Resend", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	items, ok := input["emails"].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "emails must be a non-empty array.")
	}
	emails := make([]any, 0, len(items))
	for _, item := range items {
		email, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "each batch email must be an object.")
		}
		_, hasHTML := email["html"]
		_, hasText := email["text"]
		_, hasTemplate := email["template"]
		if !hasHTML && !hasText && !hasTemplate {
			return nil, contract.Errorf(contract.ErrInvalidInput, "each batch email requires html, text, or template.")
		}
		if hasTemplate && (hasHTML || hasText) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "template cannot be used with html or text.")
		}
		emails = append(emails, resendBatchEmailBody(email))
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if key := providers.ProviderOptionalString(input, "idempotencyKey"); key != "" {
		headers["idempotency-key"] = key
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "Resend", providers.APIKeyAuth{}, "", providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/emails/batch",
		Headers: headers,
		Body:    emails,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Resend response must be an object.")
	}
	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Resend batch response did not include data.")
	}
	ids := make([]any, 0, len(data))
	for _, item := range data {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Resend batch item must be an object.")
		}
		id, _ := entry["id"].(string)
		if id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Resend batch item did not include id.")
		}
		ids = append(ids, id)
	}

	return map[string]any{"emailIds": ids}, nil
}

func resendIsListAction(action string) bool {
	switch action {
	case "resend.list_sent_emails", "resend.list_received_emails",
		"resend.list_sent_email_attachments", "resend.list_received_email_attachments":
		return true
	default:
		return false
	}
}

func resendBatchEmailBody(input map[string]any) map[string]any {
	body := providers.ProviderCompactMap(providers.ProviderPickMap(input,
		"from", "to", "subject", "html", "text", "cc", "bcc", "replyTo", "headers", "tags", "template"))
	if replyTo, ok := body["replyTo"]; ok {
		body["reply_to"] = replyTo
		delete(body, "replyTo")
	}
	if template, ok := body["template"].(map[string]any); ok {
		out := map[string]any{}
		if id, err := providers.ProviderInputString(template, "id"); err == nil {
			out["id"] = id
		}
		if variables, ok := template["variables"]; ok {
			out["variables"] = variables
		}
		body["template"] = out
	}
	if tags, ok := body["tags"].([]any); ok {
		normalized := make([]any, 0, len(tags))
		for _, item := range tags {
			tag, ok := item.(map[string]any)
			if !ok {
				continue
			}
			normalized = append(normalized, providers.ProviderCompactMap(providers.ProviderPickMap(tag, "name", "value")))
		}
		body["tags"] = normalized
	}

	return body
}

func resendNormalizeEmail(email map[string]any, received bool) map[string]any {
	out := map[string]any{
		"id":        email["id"],
		"messageId": email["message_id"],
		"to":        email["to"],
		"from":      email["from"],
		"createdAt": email["created_at"],
		"bcc":       email["bcc"],
		"cc":        email["cc"],
		"replyTo":   email["reply_to"],
		"subject":   email["subject"],
	}
	if out["id"] == nil || out["from"] == nil || out["createdAt"] == nil {
		return email
	}
	if received {
		out["attachments"] = email["attachments"]
	} else {
		out["lastEvent"] = email["last_event"]
		out["scheduledAt"] = email["scheduled_at"]
		out["html"] = email["html"]
		out["text"] = email["text"]
		out["tags"] = email["tags"]
	}

	return out
}

func resendNormalizeAttachment(attachment map[string]any) map[string]any {
	out := map[string]any{}
	for outKey, key := range map[string]string{
		"id":                 "id",
		"filename":           "filename",
		"size":               "size",
		"contentType":        "content_type",
		"contentDisposition": "content_disposition",
		"contentId":          "content_id",
		"downloadUrl":        "download_url",
		"expiresAt":          "expires_at",
	} {
		out[outKey] = attachment[key]
	}

	return out
}
