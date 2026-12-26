package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var recallaiRegionBaseURLs = map[string]string{
	"us-east-1":      "https://us-east-1.recall.ai",
	"us-west-2":      "https://us-west-2.recall.ai",
	"eu-central-1":   "https://eu-central-1.recall.ai",
	"ap-northeast-1": "https://ap-northeast-1.recall.ai",
}

type recallaiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRecallaiExecutor() *recallaiExecutor {
	return &recallaiExecutor{client: http.DefaultClient}
}

type recallaiCredential struct {
	APIKey string `json:"apiKey"`
	Region string `json:"region"`
}

func (e *recallaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential recallaiCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Recall.ai Connection credential needs an apiKey.")
	}
	var baseURL string
	var err error
	baseURL = e.baseURL
	if baseURL == "" {
		baseURL, err = recallaiBaseURL(credential.Region)
		if err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%v", err)
		}
	}
	secret := strings.TrimSpace(credential.APIKey)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "recallai.create_bot":
		meetingURL, err := providers.ProviderInputString(input, "meeting_url")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"meeting_url": strings.TrimSpace(meetingURL)}
		for _, key := range []string{"bot_name", "join_at"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				payload[key] = value
			}
		}
		for _, key := range []string{"recording_config", "automatic_leave"} {
			if object, ok, err := providers.ProviderObject(input, key); err != nil {
				return nil, err
			} else if ok {
				payload[key] = object
			}
		}
		if object, ok, err := providers.ProviderObject(input, "metadata"); err != nil {
			return nil, err
		} else if ok {
			payload["metadata"] = object
		}
		method, path, body = http.MethodPost, "/api/v1/bot/", payload

	case "recallai.list_bots":
		if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(value))
		}
		for _, key := range []string{"meeting_url", "join_at_after", "join_at_before", "use_cursor"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		for _, key := range []string{"platform", "status"} {
			if items, ok, err := providers.ProviderStringList(input, key); err != nil {
				return nil, err
			} else if ok {
				for _, item := range items {
					query.Add(key, item)
				}
			}
		}
		if metadata, ok, err := providers.ProviderObject(input, "metadata"); err != nil {
			return nil, err
		} else if ok {
			for key, value := range metadata {
				query.Set("metadata__"+key, providers.ProviderStringValue(value))
			}
		}
		path = "/api/v1/bot/"

	case "recallai.get_bot", "recallai.remove_bot_from_call", "recallai.delete_bot_media":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		prefix := "/api/v1/bot/" + providers.JSEncode(strings.TrimSpace(id)) + "/"
		switch req.ActionID {
		case "recallai.remove_bot_from_call":
			method, path = http.MethodPost, prefix+"leave_call/"
		case "recallai.delete_bot_media":
			method, path = http.MethodPost, prefix+"delete_media/"
		default:
			path = prefix
		}

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": "Token " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(recallaiStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if req.ActionID == "recallai.list_bots" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Recall.ai returned an invalid bot list.")
		}
		results, _ := record["results"].([]any)
		return map[string]any{
			"count":    providers.ProviderNullableNumber(record["count"]),
			"next":     providers.ProviderNullableString(record["next"]),
			"previous": providers.ProviderNullableString(record["previous"]),
			"bots":     results,
		}, nil
	}
	if payload == nil && (req.ActionID == "recallai.remove_bot_from_call" || req.ActionID == "recallai.delete_bot_media") {
		return map[string]any{"bot": nil}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recall.ai returned a non-object payload.")
	}

	return map[string]any{"bot": object}, nil
}

func recallaiBaseURL(region string) (string, error) {
	value := strings.TrimSpace(region)
	if value == "" {
		return recallaiRegionBaseURLs["us-east-1"], nil
	}
	lower := strings.ToLower(value)
	if idx := strings.Index(lower, "://"); idx >= 0 {
		lower = lower[idx+3:]
	}
	if slash := strings.Index(lower, "/"); slash >= 0 {
		lower = lower[:slash]
	}
	if lower == "api.recall.ai" || lower == "us-east-1.recall.ai" {
		lower = "us-east-1"
	}
	baseURL, ok := recallaiRegionBaseURLs[lower]
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "unsupported Recall.ai region: %s", region)
	}

	return baseURL, nil
}

func recallaiStatusError(status int, payload any) error {
	message := ""
	code := ""
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "message", "error", "code"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
		code, _ = record["code"].(string)
	}
	if message == "" {
		message = "Recall.ai request failed with HTTP " + strconv.Itoa(status) + "."
	}
	if status == http.StatusTooManyRequests || status == http.StatusInsufficientStorage {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed ||
		(status == http.StatusForbidden && code == "request_blocked") {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	return providers.ProviderStatusError(status, message)
}
