package comms

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pushByTechulusAPIBaseURL = "https://push.techulus.com/api/v1"

type pushByTechulusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPushByTechulusExecutor() *pushByTechulusExecutor {
	return &pushByTechulusExecutor{client: http.DefaultClient, baseURL: pushByTechulusAPIBaseURL}
}

var pushByTechulusActionNames = map[string]bool{
	"push_by_techulus.send_notification":       true,
	"push_by_techulus.send_group_notification": true,
}

func (e *pushByTechulusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !pushByTechulusActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Push by Techulus", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	title, err := providers.ProviderInputString(req.Input, "title")
	if err != nil {
		return nil, err
	}
	bodyText, err := providers.ProviderInputString(req.Input, "body")
	if err != nil {
		return nil, err
	}
	path := "/notify"
	if req.ActionID == "push_by_techulus.send_group_notification" {
		groupID, err := providers.ProviderInputString(req.Input, "groupId")
		if err != nil {
			return nil, err
		}
		path = "/notify/group/" + providers.JSEncode(groupID)
	}
	body := map[string]any{"title": title, "body": bodyText}
	for _, key := range []string{"sound", "channel", "link", "image"} {
		if value := providers.ProviderOptionalString(req.Input, key); value != "" {
			body[key] = value
		}
	}
	if sensitive, ok, err := providers.ProviderOptionalBool(req.Input, "timeSensitive"); err != nil {
		return nil, err
	} else if ok {
		body["timeSensitive"] = sensitive
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json", "x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Push by Techulus response must be a JSON object.")
	}
	success, ok := record["success"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Push by Techulus response is missing a boolean success field.")
	}
	result := map[string]any{"success": success}
	if message, ok := record["message"].(string); ok && message != "" {
		result["message"] = message
	}
	if responses, ok := record["responses"].([]any); ok {
		result["responses"] = responses
	}
	return result, nil
}
