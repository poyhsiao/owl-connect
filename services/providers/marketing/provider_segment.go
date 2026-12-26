package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const segmentAPIBaseURL = "https://api.segment.io/v1"

var segmentActions = map[string]bool{
	"identify": true,
	"track":    true,
	"page":     true,
	"screen":   true,
	"group":    true,
	"alias":    true,
	"batch":    true,
}

type segmentExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSegmentExecutor() *segmentExecutor {
	return &segmentExecutor{client: http.DefaultClient, baseURL: segmentAPIBaseURL}
}

func (e *segmentExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "segment.")
	if !segmentActions[action] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Segment", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if action == "batch" {
		if err := segmentValidateBatch(input["batch"]); err != nil {
			return nil, err
		}
	}
	body := make(map[string]any, len(input)+1)
	for key, value := range input {
		body[key] = value
	}
	body["writeKey"] = secret

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + "/" + action,
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := segmentErrorMessage(raw)
		if message == "" {
			message = "Segment request failed."
		}
		return nil, providers.ProviderRedactError(segmentStatusError(status, message), secret)
	}
	if parseErr != nil {
		payload = strings.TrimSpace(string(raw))
	}
	return map[string]any{"accepted": true, "status": status, "raw": payload}, nil
}

func segmentValidateBatch(value any) error {
	items, ok := value.([]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "batch must be an array.")
	}
	for i, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "batch[%d] must be an object.", i)
		}
		prefix := "batch[" + providers.ProviderStringValue(i) + "]"
		switch providers.ProviderStringOrEmpty(entry["type"]) {
		case "identify", "page", "screen":
			if err := segmentRequireIdentity(entry, prefix); err != nil {
				return err
			}
		case "track":
			if err := segmentRequireIdentity(entry, prefix); err != nil {
				return err
			}
			if providers.ProviderStringOrEmpty(entry["event"]) == "" {
				return contract.Errorf(contract.ErrInvalidInput, "%s.event is required.", prefix)
			}
		case "group":
			if err := segmentRequireIdentity(entry, prefix); err != nil {
				return err
			}
			if providers.ProviderStringOrEmpty(entry["groupId"]) == "" {
				return contract.Errorf(contract.ErrInvalidInput, "%s.groupId is required.", prefix)
			}
		default:
			return contract.Errorf(contract.ErrInvalidInput, "%s.type is not supported.", prefix)
		}
	}
	return nil
}

func segmentRequireIdentity(event map[string]any, prefix string) error {
	if providers.ProviderStringOrEmpty(event["userId"]) == "" && providers.ProviderStringOrEmpty(event["anonymousId"]) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s requires userId or anonymousId.", prefix)
	}
	return nil
}

func segmentErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		text := strings.TrimSpace(string(raw))
		if text != "" {
			return text
		}
		return ""
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "errorMessage"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if entry, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"message", "error"} {
				if text, ok := entry[key].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
		if text := providers.ProviderStringOrEmpty(errors[0]); text != "" {
			return text
		}
	}
	return ""
}

func segmentStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
