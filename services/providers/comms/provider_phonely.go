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

const phonelyBaseURL = "https://app.phonely.ai/api"

type phonelyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPhonelyExecutor() *phonelyExecutor {
	return &phonelyExecutor{client: http.DefaultClient, baseURL: phonelyBaseURL}
}

type phonelyCredential struct {
	APIKey string `json:"apiKey"`
	UserID string `json:"userId"`
}

var phonelyListCallsQuery = map[string]string{
	"limit": "limit", "offset": "offset", "customerPhoneNumber": "customer_phone_number",
	"campaignId": "campaign_id", "status": "status", "sentiment": "sentiment",
	"callType": "call_type", "outcome": "outcome", "endedReason": "ended_reason",
	"mode": "mode", "startDate": "start_date", "endDate": "end_date",
	"minDuration": "min_duration", "maxDuration": "max_duration",
}

func (e *phonelyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential phonelyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Phonely Connection credential must be JSON with an apiKey and userId.")
	}
	apiKey, userID := strings.TrimSpace(credential.APIKey), strings.TrimSpace(credential.UserID)
	if apiKey == "" || userID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Phonely Connection credential needs an apiKey and userId.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query url.Values
	var body map[string]any
	wrapArray := ""
	switch req.ActionID {
	case "phonely.list_agents":
		method, path, body, wrapArray = http.MethodPost, "/get-agents", map[string]any{"uid": userID}, "agents"
	case "phonely.get_agent":
		agentID, err := providers.ProviderInputString(input, "agentId")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/get-agent", map[string]any{"uid": userID, "agentId": agentID}
	case "phonely.get_call":
		agentID, err := providers.ProviderInputString(input, "agentId")
		if err != nil {
			return nil, err
		}
		callID, err := providers.ProviderInputString(input, "callId")
		if err != nil {
			return nil, err
		}
		method, path, body, wrapArray = http.MethodPost, "/get-call", map[string]any{
			"uid": userID, "agentId": agentID, "callId": callID,
		}, "calls"
	case "phonely.list_calls":
		agentID, err := providers.ProviderInputString(input, "agentId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/calls/"+providers.JSEncode(agentID)
		query = url.Values{}
		for source, target := range phonelyListCallsQuery {
			value := input[source]
			if list, ok := value.([]any); ok {
				for _, item := range list {
					query.Add(target, providers.ProviderStringValue(item))
				}
				continue
			}
			if value != nil {
				query.Set(target, providers.ProviderStringValue(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"X-Authorization": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(phonelyErrorMessage(payload, status), apiKey)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if wrapArray != "" {
		list, _ := payload.([]any)
		if list == nil {
			list = []any{}
		}
		return map[string]any{wrapArray: list}, nil
	}
	if req.ActionID == "phonely.get_agent" {
		return map[string]any{"agent": payload}, nil
	}
	return payload, nil
}

func phonelyErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Phonely request failed with HTTP " + strconv.Itoa(status) + "."
}
