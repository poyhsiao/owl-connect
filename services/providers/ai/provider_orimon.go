package ai

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	orimonBaseURL     = "https://channel-connector.orimon.ai/orimon/v1"
	orimonMessagePath = "/conversation/api/message"
)

// OrimonExecutor implements the Orimon chatbot message action.
type OrimonExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewOrimonExecutor() *OrimonExecutor {
	return &OrimonExecutor{}
}

func (e *OrimonExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return orimonBaseURL
}

func (e *OrimonExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *OrimonExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "orimon.send_message" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Orimon", providers.APIKeyHeader("Authorization", "apiKey "))
	if err != nil {
		return nil, err
	}

	tenantID, err := providers.ProviderInputString(req.Input, "tenantId")
	if err != nil {
		return nil, err
	}
	message, err := providers.ProviderInputString(req.Input, "message")
	if err != nil {
		return nil, err
	}
	psid := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "psid"))
	if psid == "" {
		psid = orimonUUID() + "_" + tenantID
	}
	messageID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "messageId"))
	if messageID == "" {
		messageID = orimonUUID()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + orimonMessagePath,
		Body: map[string]any{
			"type": "message",
			"info": map[string]any{
				"psid":         psid,
				"sender":       "user",
				"tenantId":     tenantID,
				"platformName": "web",
			},
			"message": map[string]any{
				"id":   messageID,
				"type": "text",
				"payload": map[string]any{
					"text": message,
				},
			},
		},
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	text := strings.TrimSpace(string(raw))
	var payload any
	if text != "" {
		_ = json.Unmarshal(raw, &payload)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, orimonErrorMessage(payload, text, status))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Orimon response is not an object.")
	}

	return record, nil
}

func orimonErrorMessage(payload any, fallback string, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if fallback != "" {
		return fallback
	}

	return fmt.Sprintf("Orimon request failed with status %d", status)
}

func orimonUUID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80

	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}
