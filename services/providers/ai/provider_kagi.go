package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	kagiBaseURL         = "https://kagi.com/api/v0"
	kagiSummarizePath   = "/summarize"
	kagiMaxRequestBytes = 1000000
)

var kagiTargetLanguages = map[string]bool{
	"BG": true, "CS": true, "DA": true, "DE": true, "EL": true, "EN": true,
	"ES": true, "ET": true, "FI": true, "FR": true, "HU": true, "ID": true,
	"IT": true, "JA": true, "KO": true, "LT": true, "LV": true, "NB": true,
	"NL": true, "PL": true, "PT": true, "RO": true, "RU": true, "SK": true,
	"SL": true, "SV": true, "TR": true, "UK": true, "ZH": true, "ZH-HANT": true,
}

// KagiExecutor implements the Kagi Universal Summarizer action.
type KagiExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewKagiExecutor() *KagiExecutor {
	return &KagiExecutor{}
}

func (e *KagiExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return kagiBaseURL
}

func (e *KagiExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *KagiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "kagi.summarize" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Kagi", providers.APIKeyHeader("Authorization", "Bot "))
	if err != nil {
		return nil, err
	}

	body := map[string]any{}
	for _, name := range []string{"url", "text", "engine", "summary_type"} {
		if value := providers.ProviderOptionalString(req.Input, name); value != "" {
			body[name] = value
		}
	}
	if _, hasURL := body["url"]; hasURL {
		if _, hasText := body["text"]; hasText {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url and text are mutually exclusive.")
		}
	} else if _, hasText := body["text"]; !hasText {
		return nil, contract.Errorf(contract.ErrInvalidInput, "One of url or text is required.")
	}
	if language := strings.ToUpper(strings.TrimSpace(providers.ProviderOptionalString(req.Input, "target_language"))); language != "" {
		if !kagiTargetLanguages[language] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported target_language.")
		}
		body["target_language"] = language
	}
	if cache, ok := req.Input["cache"].(bool); ok {
		body["cache"] = cache
	}

	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The request body is not JSON serializable.")
	}
	if len(rawBody) > kagiMaxRequestBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Kagi request exceeds the 1 MB limit; use a document URL instead.")
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL() + kagiSummarizePath,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	apiKey := strings.TrimPrefix(auth.HeaderValue, "Bot ")
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, kagiErrorMessage(payload, apiKey, status))
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kagi returned invalid JSON")
	}

	record, _ := payload.(map[string]any)
	messages := kagiErrorMessages(record["error"])
	if len(messages) > 0 {
		message := strings.Join(messages, "; ")
		message = providers.ProviderRedactKey(message, apiKey)
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kagi response is not an object")
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kagi summary data is not an object")
	}
	if _, ok := data["output"].(string); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kagi response is missing summary text")
	}

	return record, nil
}

func kagiErrorMessage(payload any, apiKey string, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if messages := kagiErrorMessages(record["error"]); len(messages) > 0 {
			return providers.ProviderRedactKey(strings.Join(messages, "; "), apiKey)
		}
	}

	return fmt.Sprintf("Kagi request failed with HTTP %d", status)
}

func kagiErrorMessages(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}

	messages := make([]string, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		message, ok := record["msg"].(string)
		if !ok || message == "" {
			continue
		}
		if code, ok := record["code"]; ok && code != nil {
			message = fmt.Sprintf("%v: %s", code, message)
		}
		messages = append(messages, message)
	}

	return messages
}
