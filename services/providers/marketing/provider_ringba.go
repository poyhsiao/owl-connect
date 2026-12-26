package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ringbaBaseURL = "https://api.ringba.com/v2"

type ringbaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRingbaExecutor() *ringbaExecutor {
	return &ringbaExecutor{client: http.DefaultClient, baseURL: ringbaBaseURL}
}

func (e *ringbaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey    string `json:"apiKey"`
		AccountID string `json:"accountId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Ringba Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	switch req.ActionID {
	case "ringba.get_account":
		path = "/ringbaaccounts"
	case "ringba.list_campaigns", "ringba.get_campaign", "ringba.list_publishers", "ringba.get_publisher", "ringba.list_numbers", "ringba.get_number":
		accountID := providers.ProviderOptionalString(input, "accountId")
		if accountID == "" {
			accountID = strings.TrimSpace(credential.AccountID)
		}
		if accountID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "accountId is required when the Ringba connection does not have a default account.")
		}
		base := "/" + providers.JSEncode(accountID)
		switch req.ActionID {
		case "ringba.list_campaigns":
			path = base + "/campaigns"
		case "ringba.get_campaign":
			campaignID, err := providers.ProviderInputString(input, "campaignId")
			if err != nil {
				return nil, err
			}
			if !strings.HasPrefix(campaignID, "CA") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "campaignId must start with the uppercase CA prefix.")
			}
			path = base + "/campaigns/" + providers.JSEncode(campaignID)
		case "ringba.list_publishers":
			path = base + "/Publishers"
		case "ringba.get_publisher":
			id, err := providers.ProviderInputString(input, "publisherId")
			if err != nil {
				return nil, err
			}
			path = base + "/Publishers/" + providers.JSEncode(id)
		case "ringba.list_numbers":
			path = base + "/numbers"
		case "ringba.get_number":
			id, err := providers.ProviderInputString(input, "numberId")
			if err != nil {
				return nil, err
			}
			path = base + "/numbers/" + providers.JSEncode(id)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: map[string]string{"Authorization": "Token " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(ringbaStatusError(status, payload), secret)
	}
	if payload == nil {
		return map[string]any{}, nil
	}

	return payload, nil
}

func ringbaStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Ringba request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
