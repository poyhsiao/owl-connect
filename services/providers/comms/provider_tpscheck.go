package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tpscheckBaseURL = "https://api.tpscheck.uk"

// TpscheckExecutor implements the TPSCheck credits and phone checks.
type TpscheckExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewTpscheckExecutor() *TpscheckExecutor {
	return &TpscheckExecutor{}
}

func (e *TpscheckExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return tpscheckBaseURL
}

func (e *TpscheckExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *TpscheckExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "tpscheck.get_credits", "tpscheck.check_phone", "tpscheck.batch_check_phones":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "TPSCheck", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "tpscheck.get_credits":
		return e.request(ctx, auth, http.MethodGet, "/credits", nil)
	case "tpscheck.check_phone":
		phone, err := providers.ProviderInputString(req.Input, "phone")
		if err != nil {
			return nil, err
		}

		return e.request(ctx, auth, http.MethodPost, "/check?version=2", map[string]any{"phone": strings.TrimSpace(phone)})
	default:
		phones, err := tpscheckPhones(req.Input["phones"])
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodPost, "/batch?version=2", map[string]any{"phones": phones})
		if err != nil {
			return nil, err
		}
		record := payload.(map[string]any)
		results, ok := record["results"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "results must be an array")
		}
		normalized := make([]any, 0, len(results))
		for _, item := range results {
			result, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "results must be an array of objects")
			}
			normalized = append(normalized, result)
		}
		record["results"] = normalized
		if _, ok := tpscheckOptionalInteger(record["total"]); !ok {
			record["total"] = len(normalized)
		}

		return record, nil
	}
}

func (e *TpscheckExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, body map[string]any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL() + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := tpscheckPayload(raw)
	if status < 200 || status >= 300 {
		message := tpscheckErrorMessage(payload)
		if message == "" {
			message = "TPSCheck request failed with " + strconv.Itoa(status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TPSCheck %s returned a non-object response", path)
	}

	return record, nil
}

func tpscheckPhones(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "phones is required")
	}
	phones := make([]any, 0, len(items))
	for _, item := range items {
		phone, ok := item.(string)
		if !ok || strings.TrimSpace(phone) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "phones is required")
		}
		phones = append(phones, strings.TrimSpace(phone))
	}

	return phones, nil
}

func tpscheckPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func tpscheckErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"detail", "message", "error"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func tpscheckOptionalInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}
