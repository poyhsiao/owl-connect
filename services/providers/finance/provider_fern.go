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

const fernDefaultBaseURL = "https://api.fernhq.com"

type fernExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFernExecutor() *fernExecutor {
	return &fernExecutor{client: http.DefaultClient, baseURL: fernDefaultBaseURL}
}

func (e *fernExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fern", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "fern.list_customers":
		path = "/customers"
		for _, key := range []string{"pageToken", "organizationId"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("pageSize", strconv.Itoa(value))
		}
	case "fern.get_customer":
		id, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		path = "/customers/" + providers.JSEncode(id)
		for _, key := range []string{"includeVerification", "includePaymentMethods"} {
			if value, ok := req.Input[key]; ok && value != nil {
				flag, isBool := value.(bool)
				if !isBool {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", key)
				}
				query.Set(key, strconv.FormatBool(flag))
			}
		}
	case "fern.list_payment_accounts":
		path = "/payment-accounts"
		for _, key := range []string{"customerId", "pageToken"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("pageSize", strconv.Itoa(value))
		}
	case "fern.get_payment_account":
		id, err := providers.ProviderInputString(req.Input, "paymentAccountId")
		if err != nil {
			return nil, err
		}
		path = "/payment-accounts/" + providers.JSEncode(id)
	case "fern.get_exchange_rate":
		path = "/exchange-rates"
		for _, key := range []string{"sourceCurrency", "sourcePaymentMethod", "sourceAmount", "destinationPaymentMethod", "destinationCurrency"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
	case "fern.list_transactions":
		path = "/transactions"
		for _, key := range []string{"pageToken", "customerId", "paymentAccountId", "organizationId"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("pageSize", strconv.Itoa(value))
		}
	case "fern.get_transaction":
		id, err := providers.ProviderInputString(req.Input, "transactionId")
		if err != nil {
			return nil, err
		}
		path = "/transactions/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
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
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(fernErrorMessage(value), secret))
	}
	if value == nil {
		return map[string]any{}, nil
	}

	return value, nil
}

func fernErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
