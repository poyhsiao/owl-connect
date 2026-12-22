package services

import (
	"context"
	"net/http"

	"app/services/contract"
)

const pushinatorAPIBaseURL = "https://api.pushinator.com/api/v2"

// pushinatorExecutor implements the Pushinator channel and notification actions.
type pushinatorExecutor struct {
	client  *http.Client
	baseURL string
}

func newPushinatorExecutor() *pushinatorExecutor {
	return &pushinatorExecutor{client: http.DefaultClient, baseURL: pushinatorAPIBaseURL}
}

func (e *pushinatorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Pushinator", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := "/channels"
	createChannel := true
	switch req.ActionID {
	case "pushinator.create_channel":
	case "pushinator.send_notification":
		path = "/notifications/send"
		createChannel = false
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    req.Input,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, err := providerJSONObject(raw, "Pushinator response")
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providerStatusError(status, "Pushinator returned invalid JSON.")
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Pushinator returned invalid JSON.")
	}

	if status < 200 || status >= 300 || payload["success"] == false {
		message, _ := payload["message"].(string)
		if message == "" {
			message = http.StatusText(status)
		}
		if status < 200 || status >= 300 {
			return nil, providerStatusError(status, "Pushinator request failed: "+message)
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Pushinator request failed: %s", message)
	}

	if createChannel {
		return map[string]any{"channel": payload}, nil
	}

	return payload, nil
}
