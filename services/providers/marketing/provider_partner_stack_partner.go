package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const partnerStackPartnerAPIBaseURL = "https://api.partnerstack.com/api/v2"

type partnerStackPartnerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPartnerStackPartnerExecutor() *partnerStackPartnerExecutor {
	return &partnerStackPartnerExecutor{client: http.DefaultClient, baseURL: partnerStackPartnerAPIBaseURL}
}

var partnerStackPartnerQuery = map[string][]string{
	"partner_stack_partner.get_marketplace_program":   {"company_key"},
	"partner_stack_partner.list_marketplace_programs": {"min_created", "max_created", "category", "limit", "starting_after", "ending_before"},
	"partner_stack_partner.list_partnerships":         {"order_by", "has_sub_id", "include_offers", "include_archived", "limit", "starting_after", "ending_before"},
	"partner_stack_partner.list_payouts":              {"min_created", "max_created", "order_by", "limit", "starting_after", "ending_before"},
	"partner_stack_partner.list_rewards":              {"company_key", "payment_status", "max_created", "min_created", "order_by", "group_key", "customer_key", "invoice_key", "status", "exclude_drip_rewards", "hide_archived_rewards", "empty_line_id", "keywords", "description", "distinct_description", "distinct_decline_reason", "limit", "starting_after", "ending_before"},
}

var partnerStackPartnerPaths = map[string]string{
	"partner_stack_partner.get_marketplace_program":   "marketplace/programs",
	"partner_stack_partner.list_marketplace_programs": "marketplace/programs",
	"partner_stack_partner.list_partnerships":         "partnerships",
	"partner_stack_partner.list_payouts":              "payouts",
	"partner_stack_partner.list_rewards":              "rewards",
}

var partnerStackPartnerKeys = map[string]string{
	"list_marketplace_programs": "programs",
	"list_partnerships":         "partnerships",
	"list_payouts":              "payouts",
	"list_rewards":              "rewards",
}

func (e *partnerStackPartnerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := partnerStackPartnerPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PartnerStack Partner", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "partner_stack_partner.get_marketplace_program" {
		if _, err := providers.ProviderInputString(input, "company_key"); err != nil {
			return nil, err
		}
	}
	query := url.Values{}
	for _, key := range partnerStackPartnerQuery[req.ActionID] {
		if value, present := input[key]; present && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + "/" + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(partnerStackPartnerStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "PartnerStack Partner returned an invalid JSON payload."), secret)
	}
	if key, list := partnerStackPartnerKeys[actionShort(req.ActionID)]; list {
		data, _ := record["data"].(map[string]any)
		if data == nil {
			data = record
		}
		items, _ := data["items"].([]any)
		if items == nil {
			if array, ok := data[key].([]any); ok {
				items = array
			}
		}
		if items == nil {
			items = []any{}
		}
		return map[string]any{key: items, "has_more": data["has_more"]}, nil
	}
	if data, ok := record["data"].(map[string]any); ok {
		return data, nil
	}

	return record, nil
}

func actionShort(action string) string {
	const prefix = "partner_stack_partner."
	if len(action) > len(prefix) {
		return action[len(prefix):]
	}

	return action
}

func partnerStackPartnerStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
