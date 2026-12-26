package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const detectLanguageBaseURL = "https://ws.detectlanguage.com/v3"

type detectLanguageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDetectLanguageExecutor() *detectLanguageExecutor {
	return &detectLanguageExecutor{}
}

func (e *detectLanguageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "detect_language.detect_text", "detect_language.detect_texts",
		"detect_language.get_account_status", "detect_language.list_languages":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Detect Language", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if err := e.validateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}

	headers := providers.ProviderRequestHeaders(auth, nil)
	base := e.baseURL
	if base == "" {
		base = detectLanguageBaseURL
	}

	switch req.ActionID {
	case "detect_language.detect_text":
		payload, err := e.call(ctx, http.MethodPost, "/detect", headers, map[string]any{"q": req.Input["text"]}, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"detections": detectLanguageCandidates(payload)}, nil
	case "detect_language.detect_texts":
		payload, err := e.call(ctx, http.MethodPost, "/detect-batch", headers, map[string]any{"q": req.Input["texts"]}, secret)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Detect Language returned an invalid batch response.")
		}
		results := make([]any, 0, len(items))
		for _, item := range items {
			results = append(results, detectLanguageCandidates(item))
		}
		return map[string]any{"results": results}, nil
	case "detect_language.get_account_status":
		payload, err := e.call(ctx, http.MethodGet, "/account/status", headers, nil, secret)
		if err != nil {
			return nil, err
		}
		return detectLanguageAccountStatus(payload)
	default:
		payload, err := e.call(ctx, http.MethodGet, "/languages", headers, nil, secret)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Detect Language returned an invalid languages response.")
		}
		languages := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Detect Language returned an invalid language entry.")
			}
			languages = append(languages, map[string]any{"code": record["code"], "name": record["name"]})
		}
		return map[string]any{"languages": languages}, nil
	}
}

func (e *detectLanguageExecutor) validateInput(action string, input map[string]any) error {
	switch action {
	case "detect_language.detect_text":
		text, err := providers.ProviderInputString(input, "text")
		if err != nil || strings.TrimSpace(text) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "text must be a non-empty string.")
		}
	case "detect_language.detect_texts":
		texts, err := providers.ProviderInputStrings(input, "texts")
		if err != nil || len(texts) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "texts must be a non-empty array of strings.")
		}
	}

	return nil
}

func (e *detectLanguageExecutor) call(ctx context.Context, method, path string, headers map[string]string, body any, secret string) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = detectLanguageBaseURL
	}

	return providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     base + path,
		Body:    body,
		Headers: headers,
	}, "Detect Language", secret)
}

func detectLanguageCandidates(payload any) []any {
	items, _ := payload.([]any)
	candidates := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		candidates = append(candidates, map[string]any{"language": record["language"], "score": record["score"]})
	}

	return candidates
}

func detectLanguageAccountStatus(payload any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Detect Language returned an invalid account status.")
	}
	var planExpires any
	if value, ok := record["plan_expires"].(string); ok {
		planExpires = value
	}

	return map[string]any{
		"date":               record["date"],
		"requests":           record["requests"],
		"bytes":              record["bytes"],
		"plan":               record["plan"],
		"planExpires":        planExpires,
		"dailyRequestsLimit": record["daily_requests_limit"],
		"dailyBytesLimit":    record["daily_bytes_limit"],
		"status":             record["status"],
	}, nil
}

func NewDetectLanguageProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Detect Language", detectLanguageBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	})
}
