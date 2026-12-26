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

const openExchangeRatesAPIBaseURL = "https://openexchangerates.org/api"

type openExchangeRatesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenExchangeRatesExecutor() *openExchangeRatesExecutor {
	return &openExchangeRatesExecutor{client: http.DefaultClient, baseURL: openExchangeRatesAPIBaseURL}
}

func (e *openExchangeRatesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Open Exchange Rates", providers.APIKeyQuery("app_id"))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	includeAppID := true
	switch req.ActionID {
	case "open_exchange_rates.get_currencies":
		path = "/currencies.json"
		includeAppID = false
	case "open_exchange_rates.get_latest_rates":
		path = "/latest.json"
		openExchangeRatesRatesQuery(query, req.Input)
	case "open_exchange_rates.get_historical_rates":
		date, err := providers.ProviderInputString(req.Input, "date")
		if err != nil {
			return nil, err
		}
		path = "/historical/" + providers.JSEncode(date) + ".json"
		openExchangeRatesRatesQuery(query, req.Input)
	case "open_exchange_rates.get_timeseries_rates":
		start, err := providers.ProviderInputString(req.Input, "startDate")
		if err != nil {
			return nil, err
		}
		end, err := providers.ProviderInputString(req.Input, "endDate")
		if err != nil {
			return nil, err
		}
		if start > end {
			return nil, contract.Errorf(contract.ErrInvalidInput, "startDate must be earlier than or equal to endDate.")
		}
		path = "/time-series.json"
		query.Set("start", start)
		query.Set("end", end)
		openExchangeRatesRatesQuery(query, req.Input)
	case "open_exchange_rates.convert_currency":
		amount, ok, err := providers.ProviderOptionalNumber(req.Input, "amount")
		if err != nil {
			return nil, err
		}
		if !ok || amount <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "amount must be a positive number.")
		}
		from, err := providers.ProviderInputString(req.Input, "from")
		if err != nil {
			return nil, err
		}
		to, err := providers.ProviderInputString(req.Input, "to")
		if err != nil {
			return nil, err
		}
		path = "/convert/" + providers.JSEncode(strconv.FormatFloat(amount, 'f', -1, 64)) + "/" +
			providers.JSEncode(from) + "/" + providers.JSEncode(to)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if includeAppID {
		query.Set(auth.QueryName, auth.QueryValue)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if payloadError(payload) || status < 200 || status >= 300 {
		message := openExchangeRatesErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Open Exchange Rates returned an invalid JSON response.")
	}

	return payload, nil
}

func openExchangeRatesRatesQuery(query url.Values, input map[string]any) {
	if base := providers.ProviderOptionalString(input, "base"); base != "" {
		query.Set("base", base)
	}
	if symbols, ok, err := providers.ProviderOptionalStrings(input, "symbols"); err == nil && ok {
		cleaned := make([]string, 0, len(symbols))
		for _, symbol := range symbols {
			if trimmed := strings.TrimSpace(symbol); trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		if len(cleaned) > 0 {
			query.Set("symbols", strings.Join(cleaned, ","))
		}
	}
	if show, ok, err := providers.OptionalBool(input, "showAlternative"); err == nil && ok {
		query.Set("show_alternative", strconv.FormatBool(show))
	}
}

func payloadError(payload any) bool {
	record, ok := payload.(map[string]any)
	return ok && record["error"] == true
}

func openExchangeRatesErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"description", "message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}
