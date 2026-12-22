package services

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
)

const podAIBaseURL = "https://api.callpod.ai"

// podAIExecutor implements the Pod AI outbound call action.
type podAIExecutor struct {
	client  *http.Client
	baseURL string
}

func newPodAIExecutor() *podAIExecutor {
	return &podAIExecutor{client: http.DefaultClient, baseURL: podAIBaseURL}
}

func (e *podAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "pod_ai.create_outbound_call" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Pod AI", apiKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for _, name := range []string{"target_phone_number", "from_phone_number", "agent_id"} {
		value, err := providerInputString(req.Input, name)
		if err != nil {
			return nil, err
		}
		body[name] = value
	}
	if metadata, ok := req.Input["metadata"]; ok && metadata != nil {
		object, ok := metadata.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "metadata must be an object.")
		}
		body["metadata"] = object
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/v1/outbound/calls",
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providerRedactError(err, auth.HeaderValue)
	}

	payload, err := providerJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pod AI returned invalid JSON.")
	}
	record, isRecord := payload.(map[string]any)
	if payload != nil && !isRecord {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pod AI returned a non-object JSON payload.")
	}
	if status < 200 || status >= 300 {
		return nil, podAIStatusError(status, providerRedactKey(podAIErrorMessage(record), auth.HeaderValue))
	}
	if !isRecord {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pod AI returned an empty response body.")
	}

	return map[string]any{"call": record}, nil
}

func podAIStatusError(status int, message string) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providerStatusError(http.StatusUnauthorized, message)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return providerStatusError(http.StatusBadRequest, message)
	case status == http.StatusNotFound:
		return providerStatusError(http.StatusNotFound, message)
	case status == http.StatusTooManyRequests:
		return providerStatusError(status, message)
	case status >= 500:
		return providerStatusError(http.StatusBadGateway, message)
	default:
		return providerStatusError(http.StatusInternalServerError, message)
	}
}

func podAIErrorMessage(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	if object, ok := payload["error"].(map[string]any); ok {
		if message, ok := object["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	for _, name := range []string{"message", "error", "detail"} {
		if message, ok := payload[name].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
