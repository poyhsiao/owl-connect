package finance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const currencyapiDefaultBaseURL = "https://api.currencyapi.com"

type currencyapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCurrencyapiExecutor() *currencyapiExecutor {
	return &currencyapiExecutor{client: http.DefaultClient, baseURL: currencyapiDefaultBaseURL}
}

func (e *currencyapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "currencyapi.get_api_status":
		path = "/v3/status"
	case "currencyapi.get_supported_currencies":
		path = "/v3/currencies"
		if err := currencyapiOptionalQuery(query, req.Input, "currencies", "type"); err != nil {
			return nil, err
		}
	case "currencyapi.get_latest_rates":
		path = "/v3/latest"
		if err := currencyapiOptionalQuery(query, req.Input, "base_currency", "currencies", "type"); err != nil {
			return nil, err
		}
	case "currencyapi.get_historical_rates":
		path = "/v3/historical"
		date, err := providers.ProviderInputString(req.Input, "date")
		if err != nil {
			return nil, err
		}
		query.Set("date", date)
		if err := currencyapiOptionalQuery(query, req.Input, "base_currency", "currencies", "type"); err != nil {
			return nil, err
		}
	case "currencyapi.convert_currency":
		path = "/v3/convert"
		value, ok, err := providers.ProviderOptionalNumber(req.Input, "value")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "value must be a finite number.")
		}
		query.Set("value", strconv.FormatFloat(value, 'f', -1, 64))
		if err := currencyapiOptionalQuery(query, req.Input, "date", "base_currency", "currencies", "type"); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "currencyapi", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path + currencyapiQuerySuffix(query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "currencyapi returned invalid JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "currencyapi response must be an object")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(currencyapiErrorMessage(record, status), secret))
	}

	if req.ActionID == "currencyapi.get_api_status" {
		accountID, ok, err := providers.ProviderOptionalInt(record, "account_id")
		if err != nil || !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "currencyapi returned invalid account_id")
		}
		return map[string]any{"account_id": float64(accountID), "quotas": record["quotas"]}, nil
	}
	return record, nil
}

func currencyapiOptionalQuery(query url.Values, input map[string]any, fields ...string) error {
	for _, field := range fields {
		switch value := input[field].(type) {
		case nil:
		case string:
			if strings.TrimSpace(value) != "" {
				if field == "type" && !currencyapiOneOf(value, "fiat", "metal", "crypto") {
					return contract.Errorf(contract.ErrInvalidInput, "type must be fiat, metal or crypto.")
				}
				query.Set(field, value)
			}
		case []any:
			values := make([]string, 0, len(value))
			for _, item := range value {
				text, ok := item.(string)
				if !ok || strings.TrimSpace(text) == "" {
					return contract.Errorf(contract.ErrInvalidInput, "%s must be an array of non-empty strings.", field)
				}
				values = append(values, text)
			}
			if len(values) > 0 {
				query.Set(field, strings.Join(values, ","))
			}
		default:
			return contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", field)
		}
	}
	return nil
}

func currencyapiQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func currencyapiOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func currencyapiErrorMessage(record map[string]any, status int) string {
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if errorRecord, ok := record["error"].(map[string]any); ok {
		if message, ok := errorRecord["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	return fmt.Sprintf("currencyapi request failed with %d", status)
}
