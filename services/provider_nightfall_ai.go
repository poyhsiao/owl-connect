package services

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
)

const (
	nightfallAIBaseURL  = "https://api.nightfall.ai"
	nightfallAIScanPath = "/v3/scan"
)

// NightfallAIExecutor implements the Nightfall text scan action.
type NightfallAIExecutor struct {
	Client  *http.Client
	BaseURL string
}

func newNightfallAIExecutor() *NightfallAIExecutor {
	return &NightfallAIExecutor{}
}

func (e *NightfallAIExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return nightfallAIBaseURL
}

func (e *NightfallAIExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *NightfallAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "nightfall_ai.scan_text" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Nightfall AI", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	secret := strings.TrimSpace(strings.TrimPrefix(auth.HeaderValue, "Bearer "))

	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method:  http.MethodPost,
		URL:     e.baseURL() + nightfallAIScanPath,
		Body:    req.Input,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, parseErr := providerJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, nightfallAIErrorMessage(payload, secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Nightfall AI returned a non-object scan response.")
	}

	return record, nil
}

func nightfallAIErrorMessage(payload any, secret string) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, 2)
	for _, field := range []string{"message", "description"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	detail := strings.Join(parts, ": ")
	if detail == "" {
		return ""
	}
	switch code := record["code"].(type) {
	case string:
		if code != "" {
			detail = "[" + code + "] " + detail
		}
	case float64:
		detail = "[" + strconv.FormatFloat(code, 'f', -1, 64) + "] " + detail
	case int:
		detail = "[" + strconv.Itoa(code) + "] " + detail
	}

	return providerRedactKey(detail, secret)
}
