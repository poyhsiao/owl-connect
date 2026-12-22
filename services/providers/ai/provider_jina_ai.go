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

const jinaAIBaseURL = "https://api.jina.ai"

// jinaAIExecutor implements the Jina AI embeddings and rerank actions.
type jinaAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewJinaAIExecutor() *jinaAIExecutor {
	return &jinaAIExecutor{client: http.DefaultClient, baseURL: jinaAIBaseURL}
}

func (e *jinaAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "jina_ai.create_embeddings":
		return e.post(ctx, req, "/v1/embeddings")
	case "jina_ai.rerank_documents":
		return e.post(ctx, req, "/v1/rerank")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *jinaAIExecutor) post(ctx context.Context, req contract.ExecuteRequest, path string) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Jina AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if _, err := providers.ProviderInputString(req.Input, "model"); err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    req.Input,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := strings.TrimSpace(string(raw))
		if message == "" {
			message = fmt.Sprintf("Jina AI request failed with HTTP %d.", status)
		}
		if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jina AI returned invalid JSON.")
	}

	return payload, nil
}
