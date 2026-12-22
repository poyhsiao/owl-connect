package finance

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var currencyCodePattern = regexp.MustCompile(`^[A-Z]{3}$`)

// allRatesTodayExecutor implements the keyless AllRatesToday open endpoint.
type allRatesTodayExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAllRatesTodayExecutor() *allRatesTodayExecutor {
	return &allRatesTodayExecutor{client: http.DefaultClient, baseURL: "https://allratestoday.com/api/open"}
}

func (e *allRatesTodayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "allratestoday.get_latest_rates":
		return e.latestRates(ctx, req.Input)
	case "allratestoday.convert":
		return e.convert(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *allRatesTodayExecutor) latestRates(ctx context.Context, input map[string]any) (any, error) {
	base := "USD"
	if input["base"] != nil {
		code, err := currencyCode(input["base"], "base")
		if err != nil {
			return nil, err
		}
		base = code
	}

	latest, err := e.requestLatest(ctx, base)
	if err != nil {
		return nil, err
	}

	symbols, ok := input["symbols"].([]any)
	if !ok {
		return latest, nil
	}
	rates := make(map[string]any, len(symbols))
	missing := make([]string, 0)
	table, _ := latest["rates"].(map[string]any)
	for _, item := range symbols {
		code, err := currencyCode(item, "symbols")
		if err != nil {
			return nil, err
		}
		rate, exists := table[code]
		if !exists {
			missing = append(missing, code)
			continue
		}
		rates[code] = rate
	}
	if len(missing) > 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "AllRatesToday open rates do not include %s.", strings.Join(missing, ", "))
	}
	latest["rates"] = rates

	return latest, nil
}

func (e *allRatesTodayExecutor) convert(ctx context.Context, input map[string]any) (any, error) {
	from, err := currencyCode(input["from"], "from")
	if err != nil {
		return nil, err
	}
	to, err := currencyCode(input["to"], "to")
	if err != nil {
		return nil, err
	}
	amount := float64(1)
	if value, ok, err := providers.ProviderOptionalNumber(input, "amount"); err != nil {
		return nil, err
	} else if ok {
		amount = value
	}

	latest, err := e.requestLatest(ctx, from)
	if err != nil {
		return nil, err
	}
	rate := float64(1)
	if from != to {
		table, _ := latest["rates"].(map[string]any)
		value, exists := table[to]
		if !exists {
			return nil, contract.Errorf(contract.ErrInvalidInput, "AllRatesToday open rates do not include %s.", to)
		}
		rate, _ = value.(float64)
	}
	result := amount * rate
	if math.IsInf(result, 0) || math.IsNaN(result) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The converted amount is too large to represent.")
	}

	out := map[string]any{
		"from": from, "to": to, "amount": amount, "rate": rate, "result": result, "date": latest["date"],
	}
	if attribution, _ := latest["attribution"].(string); attribution != "" {
		out["attribution"] = attribution
	}

	return out, nil
}

func (e *allRatesTodayExecutor) requestLatest(ctx context.Context, base string) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/latest/" + url.PathEscape(base),
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := strings.TrimSpace(string(raw))
		if len(message) > 200 {
			message = message[:200]
		}
		body, _ := providers.ProviderJSONObject(raw, "AllRatesToday error response")
		if text, _ := body["message"].(string); text != "" {
			message = text
		}
		if body["error-type"] == "unsupported-code" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	body, err := providers.ProviderJSONObject(raw, "AllRatesToday response")
	if err != nil {
		return nil, err
	}
	if body["result"] != "success" {
		message, _ := body["message"].(string)
		if message == "" {
			message = "AllRatesToday returned an error result"
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	table, ok := body["rates"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AllRatesToday response has no rates table")
	}
	rates := make(map[string]any, len(table))
	for code, value := range table {
		if rate, ok := value.(float64); ok && rate > 0 && !math.IsInf(rate, 0) && !math.IsNaN(rate) {
			rates[code] = rate
		}
	}
	date, _ := body["date"].(string)
	if date == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AllRatesToday response has no date")
	}

	out := map[string]any{"base": base, "date": date, "rates": rates}
	for _, field := range []string{"last_updated", "next_update", "source", "attribution"} {
		key := map[string]string{"last_updated": "time_last_update_utc", "next_update": "time_next_update_utc", "source": "source", "attribution": "attribution"}[field]
		if value, _ := body[key].(string); value != "" {
			out[field] = value
		}
	}
	if code, _ := body["base_code"].(string); code != "" {
		out["base"] = code
	}

	return out, nil
}

func currencyCode(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}
	code := strings.ToUpper(strings.TrimSpace(text))
	if !currencyCodePattern.MatchString(code) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a three-letter currency code such as USD.", field)
	}

	return code, nil
}
