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

const currencyscoopDefaultBaseURL = "https://api.currencybeacon.com/v1"

type currencyscoopExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCurrencyscoopExecutor() *currencyscoopExecutor {
	return &currencyscoopExecutor{client: http.DefaultClient, baseURL: currencyscoopDefaultBaseURL}
}

func (e *currencyscoopExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "currencyscoop.get_currencies":
		path = "/currencies"
	case "currencyscoop.get_latest_rates":
		path = "/latest"
		currencyscoopOptionalQuery(query, req.Input, "base")
		currencyscoopSymbolsQuery(query, req.Input["symbols"])
	case "currencyscoop.get_historical_rates":
		path = "/historical"
		date, err := providers.ProviderInputString(req.Input, "date")
		if err != nil {
			return nil, err
		}
		query.Set("date", date)
		currencyscoopOptionalQuery(query, req.Input, "base")
		currencyscoopSymbolsQuery(query, req.Input["symbols"])
	case "currencyscoop.get_timeseries_rates":
		path = "/timeseries"
		start, err := providers.ProviderInputString(req.Input, "startDate")
		if err != nil {
			return nil, err
		}
		end, err := providers.ProviderInputString(req.Input, "endDate")
		if err != nil {
			return nil, err
		}
		if start > end {
			return nil, contract.Errorf(contract.ErrInvalidInput, "startDate must be earlier than or equal to endDate")
		}
		query.Set("start_date", start)
		query.Set("end_date", end)
		currencyscoopOptionalQuery(query, req.Input, "base")
		currencyscoopSymbolsQuery(query, req.Input["symbols"])
	case "currencyscoop.convert_currency":
		path = "/convert"
		from, err := providers.ProviderInputString(req.Input, "from")
		if err != nil {
			return nil, err
		}
		to, err := providers.ProviderInputString(req.Input, "to")
		if err != nil {
			return nil, err
		}
		amount, ok, err := providers.ProviderOptionalNumber(req.Input, "amount")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "amount must be a finite number.")
		}
		query.Set("from", from)
		query.Set("to", to)
		query.Set("amount", strconv.FormatFloat(amount, 'f', -1, 64))
		currencyscoopOptionalQuery(query, req.Input, "date")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CurrencyBeacon", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	query.Set("api_key", secret)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon returned invalid JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon payload must be an object")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(currencyscoopErrorMessage(record, status), secret))
	}
	meta, _ := record["meta"].(map[string]any)
	if meta == nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon returned invalid meta")
	}
	response, ok := record["response"].(map[string]any)
	if req.ActionID != "currencyscoop.get_currencies" && (!ok || response == nil) {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon returned invalid response")
	}

	switch req.ActionID {
	case "currencyscoop.get_currencies":
		items, ok := record["response"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon response is invalid")
		}
		currencies := make([]any, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon currency is invalid")
			}
			normalized := map[string]any{}
			for from, to := range map[string]string{
				"id": "id", "code": "code", "short_code": "shortCode", "name": "name",
				"precision": "precision", "subunit": "subunit", "symbol": "symbol",
				"symbol_first": "symbolFirst", "decimal_mark": "decimalMark",
				"thousands_separator": "thousandsSeparator", "countries": "countries",
			} {
				if value, ok := entry[from]; ok && value != nil {
					normalized[to] = value
				}
			}
			currencies = append(currencies, normalized)
		}
		return map[string]any{"meta": meta, "currencies": currencies}, nil
	case "currencyscoop.get_latest_rates", "currencyscoop.get_historical_rates":
		rates, ok := response["rates"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon returned invalid response.rates")
		}
		return map[string]any{"meta": meta, "base": response["base"], "date": response["date"], "rates": rates}, nil
	case "currencyscoop.get_timeseries_rates":
		rates, ok := response["rates"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "CurrencyBeacon returned invalid response.rates")
		}
		return map[string]any{
			"meta": meta, "base": response["base"], "startDate": response["start_date"],
			"endDate": response["end_date"], "ratesByDate": rates,
		}, nil
	default:
		result := map[string]any{"meta": meta}
		for from, to := range map[string]string{
			"timestamp": "timestamp", "date": "date", "from": "from",
			"to": "to", "amount": "amount", "value": "value",
		} {
			if value, ok := response[from]; ok && value != nil {
				result[to] = value
			}
		}
		return result, nil
	}
}

func currencyscoopOptionalQuery(query url.Values, input map[string]any, fields ...string) {
	for _, field := range fields {
		if text, ok := input[field].(string); ok && strings.TrimSpace(text) != "" {
			query.Set(field, strings.TrimSpace(text))
		}
	}
}

func currencyscoopSymbolsQuery(query url.Values, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	symbols := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			symbols = append(symbols, strings.TrimSpace(text))
		}
	}
	if len(symbols) > 0 {
		query.Set("symbols", strings.Join(symbols, ","))
	}
}

func currencyscoopErrorMessage(record map[string]any, status int) string {
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	for _, key := range []string{"error", "detail", "description"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
			if entry, ok := item.(map[string]any); ok {
				for _, key := range []string{"message", "error", "detail"} {
					if text, ok := entry[key].(string); ok && strings.TrimSpace(text) != "" {
						return strings.TrimSpace(text)
					}
				}
			}
		}
	}
	return fmt.Sprintf("CurrencyBeacon request failed with %d", status)
}
