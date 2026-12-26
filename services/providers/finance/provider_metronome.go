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

const metronomeAPIBaseURL = "https://api.metronome.com"

type metronomeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMetronomeExecutor() *metronomeExecutor {
	return &metronomeExecutor{client: http.DefaultClient, baseURL: metronomeAPIBaseURL}
}

func (e *metronomeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "metronome.list_customers", "metronome.get_customer", "metronome.list_billable_metrics",
		"metronome.list_invoices", "metronome.get_invoice":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Metronome", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path, listKey string
	query := url.Values{}
	switch req.ActionID {
	case "metronome.list_customers":
		path, listKey = "/v1/customers", "customers"
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		metronomeAddQuery(query, req.Input, map[string]string{
			"nextPage": "next_page", "ingestAlias": "ingest_alias", "onlyArchived": "only_archived",
		})
		for _, field := range []string{"customerIds", "salesforceAccountIds"} {
			if items, ok := req.Input[field].([]any); ok {
				queryName := "customer_ids"
				if field == "salesforceAccountIds" {
					queryName = "salesforce_account_ids"
				}
				for _, item := range items {
					if text, ok := item.(string); ok && text != "" {
						query.Add(queryName, text)
					}
				}
			}
		}
	case "metronome.get_customer":
		customerID, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		path = "/v1/customers/" + providers.JSEncode(customerID)
	case "metronome.list_billable_metrics":
		path, listKey = "/v1/billable-metrics", "billableMetrics"
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		metronomeAddQuery(query, req.Input, map[string]string{"nextPage": "next_page", "includeArchived": "include_archived"})
	case "metronome.list_invoices":
		customerID, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		path, listKey = "/v1/customers/"+providers.JSEncode(customerID)+"/invoices", "invoices"
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		metronomeAddQuery(query, req.Input, map[string]string{
			"nextPage": "next_page", "status": "status", "type": "type", "sort": "sort",
			"skipZeroQtyLineItems": "skip_zero_qty_line_items", "creditTypeId": "credit_type_id",
			"contractId": "contract_id", "startingOn": "starting_on", "endingBefore": "ending_before",
		})
	default:
		customerID, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		invoiceID, err := providers.ProviderInputString(req.Input, "invoiceId")
		if err != nil {
			return nil, err
		}
		path = "/v1/customers/" + providers.JSEncode(customerID) + "/invoices/" + providers.JSEncode(invoiceID)
		metronomeAddQuery(query, req.Input, map[string]string{"skipZeroQtyLineItems": "skip_zero_qty_line_items"})
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, metronomeErrorMessage(payload, status)), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	if listKey != "" {
		data, _ := object["data"].([]any)
		items := []any{}
		for _, item := range data {
			if entry, ok := item.(map[string]any); ok {
				items = append(items, entry)
			}
		}
		var nextPage any
		if token, ok := object["next_page"].(string); ok && token != "" {
			nextPage = token
		}
		return map[string]any{listKey: items, "nextPage": nextPage}, nil
	}
	data, ok := object["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Metronome response omitted data.")
	}
	key := "customer"
	if req.ActionID == "metronome.get_invoice" {
		key = "invoice"
	}
	return map[string]any{key: data}, nil
}

func metronomeAddQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputName, queryName := range fields {
		value, ok := input[inputName]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(queryName, typed)
			}
		case bool:
			query.Set(queryName, strconv.FormatBool(typed))
		case float64:
			query.Set(queryName, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(queryName, strconv.Itoa(typed))
		}
	}
}

func metronomeErrorMessage(payload any, status int) string {
	object, ok := payload.(map[string]any)
	if ok {
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return "Metronome request failed with status " + strconv.Itoa(status)
}
