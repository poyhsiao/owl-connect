package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const referralheroAPIBaseURL = "https://app.referralhero.com/api/v2"

var referralheroKeyMap = map[string]string{
	"page": "page", "name": "name", "website": "website", "email": "email",
	"phoneNumber": "phone_number", "cryptoWalletAddress": "crypto_wallet_address",
	"otherIdentifierValue": "other_identifier_value", "extraField": "extra_field",
	"extraField2": "extra_field_2", "extraField3": "extra_field_3", "extraField4": "extra_field_4",
	"points": "points", "stripeCustomerId": "stripe_customer_id", "tags": "tags",
	"address": "address", "city": "city", "country": "country", "status": "status",
	"transactionId": "transaction_id", "conversionCategory": "conversion_category",
	"conversionValue": "conversion_value", "device": "device", "source": "source",
	"doubleOptin": "double_optin", "referrer": "referrer", "domain": "domain",
	"advocateName": "advocate_name", "sortBy": "sort_by", "optionField": "option_field",
	"productId": "product_id",
}

type referralheroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReferralheroExecutor() *referralheroExecutor {
	return &referralheroExecutor{client: http.DefaultClient, baseURL: referralheroAPIBaseURL}
}

func (e *referralheroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ReferralHero", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query, body, ok := referralheroSpec(req.ActionID, input)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: map[string]string{"Authorization": auth.HeaderValue}}
	if body != nil {
		call.Body = body
		call.Headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(referralheroStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero returned invalid JSON.")
	}
	if payloadStatus, _ := record["status"].(string); payloadStatus == "error" {
		return nil, providers.ProviderRedactError(referralheroStatusError(status, record), secret)
	}
	return referralheroNormalize(req.ActionID, record)
}

func referralheroSpec(action string, input map[string]any) (string, string, url.Values, any, bool) {
	query := url.Values{}
	id := providers.JSEncode(providers.ProviderStringValue(input["campaignId"]))
	subscriber := providers.JSEncode(providers.ProviderStringValue(input["subscriberId"]))
	mapped := map[string]any{}
	for inputKey, bodyKey := range referralheroKeyMap {
		if value, ok := input[inputKey]; ok {
			mapped[bodyKey] = value
		}
	}
	switch action {
	case "referralhero.create_list":
		return http.MethodPost, "/lists", query, mapped, true
	case "referralhero.list_lists":
		return referralheroMappedQuery(http.MethodGet, "/lists", mapped)
	case "referralhero.get_leaderboard":
		if value, ok := input["count"]; ok && value != nil {
			query.Set("count", providers.ProviderStringValue(value))
		}
		return http.MethodGet, "/lists/" + id + "/leaderboard", query, nil, true
	case "referralhero.list_rewards":
		return http.MethodGet, "/lists/" + id + "/bonuses", query, nil, true
	case "referralhero.add_subscriber":
		return http.MethodPost, "/lists/" + id + "/subscribers", query, mapped, true
	case "referralhero.list_subscribers":
		return referralheroMappedQuery(http.MethodGet, "/lists/"+id+"/subscribers", mapped)
	case "referralhero.get_subscriber":
		return http.MethodGet, "/lists/" + id + "/subscribers/" + subscriber, query, nil, true
	case "referralhero.update_subscriber":
		return http.MethodPost, "/lists/" + id + "/subscribers/" + subscriber, query, mapped, true
	case "referralhero.delete_subscriber":
		return http.MethodDelete, "/lists/" + id + "/subscribers/" + subscriber, query, nil, true
	case "referralhero.track_conversion":
		return http.MethodPost, "/lists/" + id + "/subscribers/track_referral_conversion_event", query, mapped, true
	case "referralhero.confirm_referral":
		return http.MethodPost, "/lists/" + id + "/subscribers/" + subscriber + "/confirm", query, nil, true
	default:
		return "", "", nil, nil, false
	}
}

func referralheroMappedQuery(method, path string, mapped map[string]any) (string, string, url.Values, any, bool) {
	query := url.Values{}
	for key, value := range mapped {
		query.Set(key, providers.ProviderStringValue(value))
	}

	return method, path, query, nil, true
}

func referralheroNormalize(action string, record map[string]any) (any, error) {
	data := record["data"]
	metadata := map[string]any{
		"callsLeft": providers.ProviderNullableNumber(record["calls_left"]),
		"timestamp": providers.ProviderNullableNumber(record["timestamp"]),
	}
	switch action {
	case "referralhero.list_rewards":
		items, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero response did not include a valid rewards array.")
		}
		result := map[string]any{"rewards": items}
		for key, value := range metadata {
			result[key] = value
		}
		return result, nil
	}
	object, ok := data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero response did not include a valid data object.")
	}
	result := map[string]any{}
	switch action {
	case "referralhero.list_lists":
		items, ok := object["lists"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero response did not include a valid data.lists array.")
		}
		pagination, ok := object["pagination"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero response did not include a valid data.pagination object.")
		}
		result["lists"] = items
		result["pagination"] = pagination
	case "referralhero.get_leaderboard":
		items, ok := object["ranking"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero response did not include a valid data.ranking array.")
		}
		result["ranking"] = items
	case "referralhero.list_subscribers":
		items, ok := object["subscribers"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero response did not include a valid data.subscribers array.")
		}
		pagination, ok := object["pagination"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReferralHero response did not include a valid data.pagination object.")
		}
		result["subscribers"] = items
		result["pagination"] = pagination
	default:
		result["data"] = object
	}
	for key, value := range metadata {
		result[key] = value
	}

	return result, nil
}

func referralheroStatusError(status int, payload any) error {
	message := "ReferralHero request failed"
	code := ""
	if record, ok := payload.(map[string]any); ok {
		code, _ = record["code"].(string)
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	if status == http.StatusTooManyRequests || code == "too_many_calls" {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if code == "no_token" || code == "invalid_token" || code == "inactive_account" ||
		status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(status, message)
	}
	if status < 500 {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	return providers.ProviderStatusError(status, message)
}
