package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pilvioDefaultBaseURL = "https://api.pilvio.com/v1"

type pilvioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPilvioExecutor() *pilvioExecutor {
	return &pilvioExecutor{client: http.DefaultClient, baseURL: pilvioDefaultBaseURL}
}

type pilvioCredential struct {
	APIKey string `json:"apiKey"`
}

func (e *pilvioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pilvio", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pilvio Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	var query url.Values
	switch req.ActionID {
	case "pilvio.get_current_user":
		path = "/user-resource/user"
	case "pilvio.list_locations":
		path = "/config/locations"
	case "pilvio.list_virtual_machines":
		path = "/user-resource/vm/list"
		if slug := providers.ProviderOptionalString(input, "locationSlug"); slug != "" {
			path = "/" + url.PathEscape(slug) + path
		}
	case "pilvio.list_billing_accounts":
		path = "/payment/billing_account/list"
		query = url.Values{}
		if show, ok, err := providers.ProviderOptionalBool(input, "showShadow"); err != nil {
			return nil, err
		} else if ok && show {
			query.Set("show_shadow", "1")
		}
	case "pilvio.get_billing_account":
		id, ok, err := providers.ProviderOptionalNumber(input, "billingAccountId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "billingAccountId must be a number.")
		}
		path = "/payment/billing_account"
		query = url.Values{"billing_account_id": {providers.ProviderStringValue(id)}}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), "/"+strings.TrimPrefix(path, "/"), query)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "apikey": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Pilvio")
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pilvio returned invalid JSON.")
	}
	switch req.ActionID {
	case "pilvio.get_current_user":
		record, err := pilvioObject(payload, "Pilvio user payload")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": pilvioNormalizeUser(record), "raw": record}, nil
	case "pilvio.list_locations":
		items, err := pilvioArray(payload, "Pilvio locations payload")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, map[string]any{
				"slug":        pilvioString(item, "slug"),
				"displayName": pilvioNullableString(item, "display_name"),
				"description": pilvioNullableString(item, "description"),
				"countryCode": pilvioNullableString(item, "country_code"),
				"orderNumber": pilvioNullableNumber(item, "order_nr"),
				"isDefault":   pilvioNullableBool(item, "is_default"),
				"isPreferred": pilvioNullableBool(item, "is_preferred"),
				"raw":         item,
			})
		}
		return map[string]any{"locations": out, "raw": payload}, nil
	case "pilvio.list_billing_accounts":
		items, err := pilvioArray(payload, "Pilvio billing accounts payload")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, pilvioNormalizeBillingAccount(item))
		}
		return map[string]any{"billingAccounts": out, "raw": payload}, nil
	case "pilvio.list_virtual_machines":
		items, err := pilvioArray(payload, "Pilvio virtual machines payload")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, map[string]any{
				"id":               pilvioNullableNumber(item, "id"),
				"uuid":             pilvioNullableString(item, "uuid"),
				"name":             pilvioNullableString(item, "name"),
				"hostname":         pilvioNullableString(item, "hostname"),
				"status":           pilvioNullableString(item, "status"),
				"billingAccountId": pilvioNullableNumber(item, "billing_account"),
				"vcpus":            pilvioNullableNumber(item, "vcpu"),
				"memoryMb":         pilvioNullableNumber(item, "memory"),
				"osName":           pilvioNullableString(item, "os_name"),
				"osVersion":        pilvioNullableString(item, "os_version"),
				"privateIpv4":      pilvioNullableString(item, "private_ipv4"),
				"publicIpv4":       pilvioNullableString(item, "public_ipv4"),
				"publicIpv6":       pilvioNullableString(item, "public_ipv6"),
				"createdAt":        pilvioNullableString(item, "created_at"),
				"updatedAt":        pilvioNullableString(item, "updated_at"),
				"raw":              item,
			})
		}
		return map[string]any{"virtualMachines": out, "raw": payload}, nil
	default:
		record, err := pilvioObject(payload, "Pilvio billing account")
		if err != nil {
			return nil, err
		}
		return map[string]any{"billingAccount": pilvioNormalizeBillingAccount(record), "raw": record}, nil
	}
}

func pilvioNormalizeUser(input map[string]any) map[string]any {
	profile, _ := input["profile_data"].(map[string]any)
	var email, firstName, lastName any
	if profile != nil {
		email = pilvioNullableString(profile, "email")
		firstName = pilvioNullableString(profile, "first_name")
		lastName = pilvioNullableString(profile, "last_name")
	}
	return map[string]any{
		"id":        pilvioNullableNumber(input, "id"),
		"name":      pilvioNullableString(input, "name"),
		"email":     email,
		"firstName": firstName,
		"lastName":  lastName,
		"raw":       input,
	}
}

func pilvioNormalizeBillingAccount(input map[string]any) map[string]any {
	return map[string]any{
		"id":           pilvioNullableNumber(input, "id"),
		"title":        pilvioNullableString(input, "title"),
		"email":        pilvioNullableString(input, "email"),
		"companyName":  pilvioNullableString(input, "company_name"),
		"creditAmount": pilvioNullableNumber(input, "credit_amount"),
		"isActive":     pilvioNullableBool(input, "is_active"),
		"isDefault":    pilvioNullableBool(input, "is_default"),
		"raw":          input,
	}
}

func pilvioArray(value any, label string) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array.", label)
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s item must be an object.", label)
		}
		out = append(out, record)
	}
	return out, nil
}

func pilvioObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}
	return record, nil
}

func pilvioString(record map[string]any, key string) string {
	if text, ok := record[key].(string); ok && text != "" {
		return text
	}
	return ""
}

func pilvioNullableString(record map[string]any, key string) any {
	if text := pilvioString(record, key); text != "" {
		return text
	}
	return nil
}

func pilvioNullableNumber(record map[string]any, key string) any {
	if value, ok := record[key].(float64); ok {
		return value
	}
	return nil
}

func pilvioNullableBool(record map[string]any, key string) any {
	if value, ok := record[key].(bool); ok {
		return value
	}
	return nil
}
