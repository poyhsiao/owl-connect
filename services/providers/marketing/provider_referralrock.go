package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const referralrockAPIBaseURL = "https://api.referralrock.com"

type referralrockExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReferralrockExecutor() *referralrockExecutor {
	return &referralrockExecutor{client: http.DefaultClient, baseURL: referralrockAPIBaseURL}
}

type referralrockCredential struct {
	APIKey     string `json:"apiKey"`
	PrivateKey string `json:"privateKey"`
}

var referralrockPaths = map[string]string{
	"referralrock.list_programs":    "/api/programs",
	"referralrock.list_members":     "/api/members",
	"referralrock.list_referrals":   "/api/referrals",
	"referralrock.get_member_stats": "/api/memberstats/getsingle",
}

func (e *referralrockExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := referralrockPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential referralrockCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.PrivateKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Referral Rock Connection credential needs an apiKey and privateKey.")
	}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(credential.APIKey)+":"+strings.TrimSpace(credential.PrivateKey)))
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	for _, key := range []string{"programId", "query", "sort", "dateFrom", "dateTo", "memberId", "status", "timePeriod"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	if value, ok := input["showDisabled"].(bool); ok {
		query.Set("showDisabled", strconv.FormatBool(value))
	}
	for _, key := range []string{"offset", "count"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
			return nil, err
		} else if ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.APIKey, credential.PrivateKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(referralrockStatusError(status, payload), credential.APIKey, credential.PrivateKey)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(parseErr, credential.APIKey, credential.PrivateKey)
	}

	return payload, nil
}

func referralrockStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "Message"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
	}
	if message == "" {
		message = "Referral Rock request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
