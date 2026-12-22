package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
)

const (
	whatsableBaseURL  = "https://dashboard.whatsable.app/api/whatsapp/messages/v2.0.0"
	whatsableSendPath = "/send"
)

// WhatsableExecutor implements the WhatsAble WhatsApp message action.
type WhatsableExecutor struct {
	Client  *http.Client
	BaseURL string
}

func newWhatsableExecutor() *WhatsableExecutor {
	return &WhatsableExecutor{}
}

func (e *WhatsableExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return whatsableBaseURL
}

func (e *WhatsableExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *WhatsableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "whatsable.send_message" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "WhatsAble", apiKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	to, err := providerInputString(req.Input, "to")
	if err != nil {
		return nil, err
	}
	text, err := providerInputString(req.Input, "text")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"to": to, "text": text}
	for _, name := range []string{"attachment", "filename"} {
		if value, ok := req.Input[name].(string); ok {
			body[name] = value
		}
	}

	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method:  http.MethodPost,
		URL:     e.baseURL() + whatsableSendPath,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	trimmed := strings.TrimSpace(string(raw))
	var payload any
	parseErr := error(nil)
	if trimmed != "" {
		parseErr = json.Unmarshal(raw, &payload)
	}
	if status < 200 || status >= 300 {
		message := whatsableErrorMessage(payload)
		if message == "" && parseErr != nil {
			message = trimmed
		}
		return nil, whatsableStatusError(status, message)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsAble returned invalid JSON")
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsAble returned an invalid response")
	}

	return payload, nil
}

func whatsableStatusError(status int, message string) error {
	if message == "" {
		message = fmt.Sprintf("WhatsAble request failed with status %d", status)
	}

	switch {
	case status == http.StatusTooManyRequests:
		return providerStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providerStatusError(status, message)
	case status >= 500:
		return providerStatusError(status, message)
	default:
		return providerStatusError(http.StatusBadGateway, message)
	}
}

func whatsableErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok {
			return strings.TrimSpace(text)
		}
	}

	return ""
}
