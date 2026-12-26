package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const recurlyAPIBaseURL = "https://v3.recurly.com"

type recurlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRecurlyExecutor() *recurlyExecutor {
	return &recurlyExecutor{client: http.DefaultClient, baseURL: recurlyAPIBaseURL}
}

type recurlyRoute struct {
	method    string
	path      string
	pathParam string
	key       string
	list      bool
}

var recurlyRoutes = map[string]recurlyRoute{
	"recurly.list_accounts":       {path: "/accounts", key: "accounts", list: true},
	"recurly.get_account":         {path: "/accounts/", pathParam: "accountId", key: "account"},
	"recurly.create_account":      {method: http.MethodPost, path: "/accounts", key: "account"},
	"recurly.update_account":      {method: http.MethodPut, path: "/accounts/", pathParam: "accountId", key: "account"},
	"recurly.list_plans":          {path: "/plans", key: "plans", list: true},
	"recurly.get_plan":            {path: "/plans/", pathParam: "planId", key: "plan"},
	"recurly.create_plan":         {method: http.MethodPost, path: "/plans", key: "plan"},
	"recurly.list_subscriptions":  {path: "/subscriptions", key: "subscriptions", list: true},
	"recurly.get_subscription":    {path: "/subscriptions/", pathParam: "subscriptionId", key: "subscription"},
	"recurly.create_subscription": {method: http.MethodPost, path: "/subscriptions", key: "subscription"},
}

func (e *recurlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := recurlyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Recurly", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathParam != "" {
		id, err := providers.ProviderInputString(input, route.pathParam)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(strings.TrimSpace(id))
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	query := url.Values{}
	var body any
	if route.list {
		if nextPath := providers.ProviderOptionalString(input, "nextPath"); strings.HasPrefix(nextPath, "/") {
			path = nextPath
		} else {
			recurlySetQuery(query, input, map[string]string{
				"limit": "limit", "order": "order", "sort": "sort", "beginTime": "begin_time", "endTime": "end_time",
				"email": "email", "state": "state",
			})
			if value, ok := input["subscriber"].(bool); ok {
				query.Set("subscriber", strconv.FormatBool(value))
			}
			if input["pastDue"] == true {
				query.Set("past_due", "true")
			}
			if items, ok, err := providers.ProviderStringList(input, "ids"); err != nil {
				return nil, err
			} else if ok {
				query.Set("ids", strings.Join(items, ","))
			}
		}
	} else if method == http.MethodPost || method == http.MethodPut {
		body, err = recurlyBody(req.ActionID, input)
		if err != nil {
			return nil, err
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Recurly"), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recurly returned an invalid payload.")
	}
	if route.list {
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Recurly %s response must include a data array.", route.key)
		}
		result := map[string]any{route.key: items, "hasMore": false, "next": providers.ProviderNullableString(record["next"])}
		if value, ok := record["has_more"].(bool); ok {
			result["hasMore"] = value
		}
		return result, nil
	}

	return map[string]any{route.key: record, "raw": record}, nil
}

func recurlySetQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		if value, ok := input[inputKey]; ok && value != nil {
			query.Set(queryKey, providers.ProviderStringValue(value))
		}
	}
}

func recurlyBody(action string, input map[string]any) (any, error) {
	switch action {
	case "recurly.create_account", "recurly.update_account":
		body := map[string]any{}
		for inputKey, bodyKey := range map[string]string{
			"code": "code", "username": "username", "email": "email", "firstName": "first_name",
			"lastName": "last_name", "company": "company", "vatNumber": "vat_number",
			"preferredLocale": "preferred_locale", "preferredTimeZone": "preferred_time_zone",
		} {
			if value := providers.ProviderOptionalString(input, inputKey); value != "" {
				body[bodyKey] = value
			}
		}
		if value, ok := input["taxExempt"].(bool); ok {
			body["tax_exempt"] = value
		}
		if address, ok, err := providers.ProviderObject(input, "address"); err != nil {
			return nil, err
		} else if ok {
			converted := map[string]any{}
			for inputKey, bodyKey := range map[string]string{"street1": "street1", "street2": "street2", "city": "city", "region": "region", "postalCode": "postal_code", "country": "country", "phone": "phone"} {
				if value := providers.ProviderOptionalString(address, inputKey); value != "" {
					converted[bodyKey] = value
				}
			}
			body["address"] = converted
		}
		return body, nil
	case "recurly.create_plan":
		body := map[string]any{}
		for inputKey, bodyKey := range map[string]string{
			"code": "code", "name": "name", "intervalUnit": "interval_unit",
			"trialUnit": "trial_unit", "description": "description",
		} {
			if value := providers.ProviderOptionalString(input, inputKey); value != "" {
				body[bodyKey] = value
			}
		}
		for inputKey, bodyKey := range map[string]string{"intervalLength": "interval_length", "trialLength": "trial_length"} {
			if value, ok, err := providers.ProviderOptionalInt(input, inputKey); err != nil {
				return nil, err
			} else if ok {
				body[bodyKey] = value
			}
		}
		if currencies, ok := input["currencies"].([]any); ok {
			list := make([]any, 0, len(currencies))
			for _, item := range currencies {
				currency, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "currencies items must be objects.")
				}
				entry := map[string]any{}
				if value := providers.ProviderOptionalString(currency, "currency"); value != "" {
					entry["currency"] = value
				}
				if value, ok, err := providers.ProviderOptionalNumber(currency, "unitAmount"); err != nil {
					return nil, err
				} else if ok {
					entry["unit_amount"] = value
				}
				list = append(list, entry)
			}
			body["currencies"] = list
		}
		return body, nil
	case "recurly.create_subscription":
		accountCode, err := providers.ProviderInputString(input, "accountCode")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"account": map[string]any{"code": strings.TrimSpace(accountCode)}}
		for inputKey, bodyKey := range map[string]string{
			"planCode": "plan_code", "currency": "currency",
			"collectionMethod": "collection_method", "poNumber": "po_number",
		} {
			if value := providers.ProviderOptionalString(input, inputKey); value != "" {
				body[bodyKey] = value
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "quantity"); err != nil {
			return nil, err
		} else if ok {
			body["quantity"] = value
		}
		if value, ok, err := providers.ProviderOptionalNumber(input, "unitAmount"); err != nil {
			return nil, err
		} else if ok {
			body["unit_amount"] = value
		}
		return body, nil
	}

	return map[string]any{}, nil
}
