package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const exaBaseURL = "https://api.exa.ai"

type exaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewExaExecutor() *exaExecutor {
	return &exaExecutor{client: http.DefaultClient, baseURL: exaBaseURL}
}

var exaActions = map[string]string{
	"exa.search":       "/search",
	"exa.get_contents": "/contents",
	"exa.answer":       "/answer",
	"exa.find_similar": "/findSimilar",
}

func (e *exaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := exaActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Exa", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	if req.ActionID == "exa.search" || req.ActionID == "exa.find_similar" {
		_, hasInclude := req.Input["includeDomains"]
		_, hasExclude := req.Input["excludeDomains"]
		if hasInclude && hasExclude {
			return nil, contract.Errorf(contract.ErrInvalidInput, "includeDomains and excludeDomains cannot be provided together.")
		}
	}
	switch req.ActionID {
	case "exa.search", "exa.answer":
		if _, err := providers.ProviderInputString(req.Input, "query"); err != nil {
			return nil, err
		}
	case "exa.get_contents":
		urls, ok := req.Input["urls"].([]any)
		if !ok || len(urls) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "urls must be a non-empty array.")
		}
	case "exa.find_similar":
		if _, err := providers.ProviderInputString(req.Input, "url"); err != nil {
			return nil, err
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    req.Input,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, exaErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Exa returned invalid JSON."), secret)
	}
	if value == nil {
		return map[string]any{}, nil
	}
	return value, nil
}

func exaErrorMessage(raw []byte) string {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "detail"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
