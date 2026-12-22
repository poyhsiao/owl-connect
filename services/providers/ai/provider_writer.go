package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const writerAPIBaseURL = "https://api.writer.com"

// writerExecutor implements the Writer model listing and chat completion actions.
type writerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWriterExecutor() *writerExecutor {
	return &writerExecutor{client: http.DefaultClient, baseURL: writerAPIBaseURL}
}

func (e *writerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Writer", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/v1/models",
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	switch req.ActionID {
	case "writer.list_models":
	case "writer.create_chat_completion":
		if stream, _ := req.Input["stream"].(bool); stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions.")
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/v1/chat"
		call.Body = req.Input
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := writerErrorMessage(raw, status)
		if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return providers.ProviderJSONValue(raw)
}

func writerErrorMessage(raw []byte, status int) string {
	payload, err := providers.ProviderJSONObject(raw, "Writer error response")
	if err != nil {
		return "Writer API request failed with HTTP " + http.StatusText(status) + "."
	}
	if errors, ok := payload["errors"].([]any); ok {
		var descriptions []string
		for _, item := range errors {
			if record, ok := item.(map[string]any); ok {
				if description, ok := record["description"].(string); ok && description != "" {
					descriptions = append(descriptions, description)
				}
			}
		}
		if len(descriptions) > 0 {
			return joinMessages(descriptions)
		}
	}
	if message, ok := payload["message"].(string); ok && message != "" {
		return message
	}
	if nested, ok := payload["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && message != "" {
			return message
		}
	}

	return "Writer API request failed with HTTP " + http.StatusText(status) + "."
}

func joinMessages(messages []string) string {
	result := ""
	for index, message := range messages {
		if index > 0 {
			result += "; "
		}
		result += message
	}

	return result
}
