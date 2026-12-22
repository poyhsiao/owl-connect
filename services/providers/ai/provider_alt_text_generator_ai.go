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

const altTextGeneratorAIBaseURL = "https://alttextgeneratorai.com"

// altTextGeneratorAIExecutor implements the Alt Text Generator AI action.
type altTextGeneratorAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAltTextGeneratorAIExecutor() *altTextGeneratorAIExecutor {
	return &altTextGeneratorAIExecutor{client: http.DefaultClient, baseURL: altTextGeneratorAIBaseURL}
}

func (e *altTextGeneratorAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "alt_text_generator_ai.generate_alt_text" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Alt Text Generator AI")
	if err != nil {
		return nil, err
	}
	imageURL, err := providers.ProviderInputString(req.Input, "imageUrl")
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/api/wp",
		Body:    map[string]any{"image": imageURL, "wpkey": apiKey},
		Headers: map[string]string{"accept": "text/plain"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	text := strings.TrimSpace(string(raw))
	if status < 200 || status >= 300 {
		if text == "" {
			text = fmt.Sprintf("Alt Text Generator AI request failed with HTTP %d.", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, text), apiKey)
	}
	if text == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Alt Text Generator AI returned empty text.")
	}

	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err == nil {
		if altText, ok := parsed.(string); ok && strings.TrimSpace(altText) != "" {
			return map[string]any{"altText": strings.TrimSpace(altText)}, nil
		}
	}

	return map[string]any{"altText": text}, nil
}
