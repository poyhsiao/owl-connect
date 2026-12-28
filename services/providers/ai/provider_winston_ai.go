package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const winstonAiDefaultBaseURL = "https://api.gowinston.ai"

type winstonAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWinstonAiExecutor() *winstonAiExecutor {
	return &winstonAiExecutor{client: http.DefaultClient, baseURL: winstonAiDefaultBaseURL}
}

func (e *winstonAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Winston AI",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Prepare: winstonAiPrepare,
		Routes: map[string]providers.RESTRoute{
			"winston_ai.detect_ai_text": {
				Method: http.MethodPost,
				Path:   "/v2/ai-content-detection",
				Body:   []string{"text", "file", "website", "version", "sentences", "language", "excluded_sources", "country"},
			},
			"winston_ai.check_plagiarism": {
				Method: http.MethodPost,
				Path:   "/v2/plagiarism",
				Body:   []string{"text", "file", "website", "version", "sentences", "language", "excluded_sources", "country"},
			},
			"winston_ai.fact_check": {
				Method: http.MethodPost,
				Path:   "/v2/fact-checker",
				Body:   []string{"text", "file", "website", "version", "sentences", "language", "excluded_sources", "country"},
			},
			"winston_ai.compare_texts": {
				Method:   http.MethodPost,
				Path:     "/v2/text-compare",
				Body:     []string{"first_text", "second_text"},
				Required: []string{"first_text", "second_text"},
			},
		},
		Message: func(payload any, _ int) string {
			record, ok := payload.(map[string]any)
			if !ok {
				return ""
			}
			description := providers.ProviderOptionalString(record, "description")
			errorText := providers.ProviderOptionalString(record, "error")
			if description != "" && errorText != "" {
				return errorText + ": " + description
			}
			if description != "" {
				return description
			}
			if errorText != "" {
				return errorText
			}
			return providers.ProviderOptionalString(record, "message")
		},
		StatusError: func(status int, message string) error {
			if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(status, message)
		},
	}, req)
}

func winstonAiPrepare(_ string, input map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(input)+2)
	for key, value := range input {
		out[key] = value
	}
	if value, ok := input["fileUrl"]; ok && value != nil {
		out["file"] = value
	}
	if value, ok := input["websiteUrl"]; ok && value != nil {
		out["website"] = value
	}
	return out, nil
}
