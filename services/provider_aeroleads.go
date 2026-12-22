package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

const aeroleadsBaseURL = "https://aeroleads.com"

type aeroleadsExecutor struct {
	client  *http.Client
	baseURL string
}

func newAeroleadsExecutor() *aeroleadsExecutor {
	return &aeroleadsExecutor{client: http.DefaultClient, baseURL: aeroleadsBaseURL}
}

func (e *aeroleadsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "aeroleads.get_details_from_linkedin_url" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "AeroLeads", apiKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	linkedinURL, err := providerInputString(req.Input, "linkedin_url")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("linkedin_url", linkedinURL)

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/api/get_linkedin_details?" + query.Encode(),
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}

	payload := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AeroLeads returned malformed JSON.")
			}
			payload = map[string]any{"message": string(raw)}
		}
	}

	message := aeroleadsMessage(payload)
	if status < 200 || status >= 300 {
		return nil, aeroleadsError(status, providerRedactKey(message, auth.QueryValue))
	}
	if successful, present := aeroleadsStatusFlag(payload["successful"]); present && !successful {
		return nil, aeroleadsError(http.StatusBadRequest, providerRedactKey(message, auth.QueryValue))
	}
	if successful, present := aeroleadsStatusFlag(payload["status"]); present && !successful {
		return nil, aeroleadsError(http.StatusBadRequest, providerRedactKey(message, auth.QueryValue))
	}

	data, ok := payload["data"].(map[string]any)
	if !ok {
		data = payload
	}
	successful := true
	if value, present := aeroleadsStatusFlag(payload["successful"]); present {
		successful = value
	} else if value, present := aeroleadsStatusFlag(payload["status"]); present {
		successful = value
	}
	result := map[string]any{"data": data, "successful": successful}
	if text, ok := payload["message"].(string); ok {
		result["message"] = text
	}

	return result, nil
}

func aeroleadsMessage(payload map[string]any) string {
	if text, ok := payload["message"].(string); ok {
		return text
	}
	if text, ok := payload["error"].(string); ok {
		return text
	}
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		if text, ok := errors[0].(string); ok {
			return text
		}
	}

	return "AeroLeads request failed"
}

func aeroleadsStatusFlag(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "success", "ok":
			return true, true
		case "false", "error", "failed", "failure", "no":
			return false, true
		}
	}

	return false, false
}

func aeroleadsError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return providerStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providerStatusError(status, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providerStatusError(status, message)
	}
}
