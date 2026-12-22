package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const enchargeBaseURL = "https://api.encharge.io/v1"

// enchargeExecutor implements the Encharge transactional email action.
type enchargeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEnchargeExecutor() *enchargeExecutor {
	return &enchargeExecutor{client: http.DefaultClient, baseURL: enchargeBaseURL}
}

func (e *enchargeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "encharge.send_email" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Encharge", providers.APIKeyHeader("X-Encharge-Token", ""))
	if err != nil {
		return nil, err
	}
	body, err := enchargeSendEmailBody(req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/emails/send",
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, err := enchargePayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(enchargeErrorMessage(payload, status), auth.HeaderValue))
	}
	if payload == nil {
		return map[string]any{"ok": true}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Encharge returned an invalid JSON response.")
	}

	return map[string]any{"ok": true, "response": record}, nil
}

func enchargeSendEmailBody(input map[string]any) (map[string]any, error) {
	contentType, err := providers.ProviderInputString(input, "contentType")
	if err != nil {
		return nil, err
	}
	content, err := providers.ProviderInputString(input, "content")
	if err != nil {
		return nil, err
	}
	subject := providers.ProviderOptionalString(input, "subject")
	if contentType != "template" && strings.TrimSpace(subject) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "subject is required unless contentType is template.")
	}

	body := map[string]any{contentType: content}
	for _, name := range []string{"to", "from", "reply"} {
		if value, ok := input[name]; ok && value != nil {
			body[name] = value
		}
	}
	if subject != "" {
		body["subject"] = subject
	}
	if properties, ok := input["templateProperties"].(map[string]any); ok {
		body["templateProperties"] = properties
	}
	for _, name := range []string{"unsubscribeCheck", "UTMTags"} {
		if value, ok := input[name]; ok {
			body[name] = value
		}
	}
	for _, name := range []string{"cc", "bcc"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			body[name] = value
		}
	}

	return body, nil
}

func enchargePayload(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Encharge returned an invalid JSON response.")
	}

	return payload, nil
}

func enchargeErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if object, ok := record["error"].(map[string]any); ok {
			if message, ok := object["message"].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
		if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
		if message, ok := record["error"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return fmt.Sprintf("Encharge request failed with %d", status)
}
