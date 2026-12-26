package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const cohereAPIBaseURL = "https://api.cohere.com"

// CohereExecutor implements Cohere chat, text embedding and reranking actions.
type CohereExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCohereExecutor() *CohereExecutor {
	return &CohereExecutor{client: http.DefaultClient, baseURL: cohereAPIBaseURL}
}

func (e *CohereExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	switch req.ActionID {
	case "cohere.chat":
		if stream, ok := req.Input["stream"].(bool); ok && stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		path = "/v2/chat"
	case "cohere.embed_texts":
		if _, hasImages := req.Input["images"]; hasImages {
			return nil, contract.Errorf(contract.ErrInvalidInput, "cohere embed_texts only supports the texts field; image and mixed inputs are deferred.")
		}
		if _, hasInputs := req.Input["inputs"]; hasInputs {
			return nil, contract.Errorf(contract.ErrInvalidInput, "cohere embed_texts only supports the texts field; image and mixed inputs are deferred.")
		}
		path = "/v2/embed"
	case "cohere.rerank_documents":
		path = "/v2/rerank"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cohere", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, value := range req.Input {
		if value != nil {
			body[key] = value
		}
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Cohere", providers.JSONAPIRequest{
		Method:             http.MethodPost,
		BaseURL:            e.baseURL,
		Path:               path,
		Body:               body,
		ErrorMessageFields: []string{"message"},
	})
	if err != nil {
		return nil, err
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cohere returned a non-object JSON response.")
	}

	return payload, nil
}
