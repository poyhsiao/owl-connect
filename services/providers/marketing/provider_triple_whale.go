package marketing

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const tripleWhaleBaseURL = "https://api.triplewhale.com/api/v2/"

type tripleWhaleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTripleWhaleExecutor() *tripleWhaleExecutor {
	return &tripleWhaleExecutor{client: http.DefaultClient, baseURL: tripleWhaleBaseURL}
}

func (e *tripleWhaleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Triple Whale",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				for _, key := range []string{"message", "error", "detail", "title"} {
					if text, ok := record[key].(string); ok && text != "" {
						return text
					}
				}
			}
			return "Triple Whale request failed with HTTP " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			period, _, err := providers.ProviderObject(input, "period")
			if err != nil {
				return err
			}
			switch action {
			case "triple_whale.get_summary_page_data":
				if _, err := providers.ProviderInputString(input, "shopDomain"); err != nil {
					return err
				}
				for _, key := range []string{"start", "end"} {
					if _, err := providers.ProviderInputString(period, key); err != nil {
						return contract.Errorf(contract.ErrInvalidInput, "period.%s is required.", key)
					}
				}
			case "triple_whale.execute_custom_sql_query":
				if _, err := providers.ProviderInputString(input, "shopId"); err != nil {
					return err
				}
				if _, err := providers.ProviderInputString(input, "query"); err != nil {
					return err
				}
				for _, key := range []string{"startDate", "endDate"} {
					if _, err := providers.ProviderInputString(period, key); err != nil {
						return contract.Errorf(contract.ErrInvalidInput, "period.%s is required.", key)
					}
				}
			case "triple_whale.get_customer_journey_attribution_data":
				for _, key := range []string{"shop", "startDate", "endDate"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			period, _, _ := providers.ProviderObject(input, "period")
			switch action {
			case "triple_whale.get_summary_page_data":
				return map[string]any{
					"shopDomain": input["shopDomain"],
					"period":     map[string]any{"start": period["start"], "end": period["end"]},
					"todayHour":  input["todayHour"],
				}, nil
			case "triple_whale.execute_custom_sql_query":
				out := map[string]any{
					"shopId": input["shopId"],
					"query":  input["query"],
					"period": map[string]any{"startDate": period["startDate"], "endDate": period["endDate"]},
				}
				if value := providers.ProviderOptionalString(input, "currency"); value != "" {
					out["currency"] = value
				}
				return out, nil
			case "triple_whale.get_customer_journey_attribution_data":
				out := map[string]any{"shop": input["shop"], "startDate": input["startDate"], "endDate": input["endDate"]}
				for _, key := range []string{"page", "pageSize", "excludeJourneyData"} {
					if value, ok := input[key]; ok && value != nil {
						out[key] = value
					}
				}
				return out, nil
			default:
				return map[string]any{}, nil
			}
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Triple Whale returned invalid JSON.")
			}
			switch action {
			case "triple_whale.validate_api_key":
				return map[string]any{"valid": true, "apiKey": record}, nil
			case "triple_whale.get_summary_page_data":
				items, err := tripleWhaleObjectArray(record["metrics"], "metrics")
				if err != nil {
					return nil, err
				}
				return map[string]any{"metrics": items, "raw": record}, nil
			case "triple_whale.execute_custom_sql_query":
				items, err := tripleWhaleObjectArray(record["data"], "data")
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"success": record["success"], "message": record["message"],
					"data": items, "raw": record,
				}, nil
			default:
				out := map[string]any{
					"startDate": record["startDate"], "endDate": record["endDate"],
					"page": record["page"], "earliestDate": record["earliestDate"],
					"raw": record,
				}
				for _, key := range []string{"totalForRange", "count"} {
					if value, ok := providers.ProviderInteger(record[key]); ok {
						out[key] = value
					} else if value, ok := record[key].(float64); ok {
						out[key] = value
					} else {
						out[key] = nil
					}
				}
				items, err := tripleWhaleObjectArray(record["ordersWithJourneys"], "ordersWithJourneys")
				if err != nil {
					return nil, err
				}
				out["ordersWithJourneys"] = items
				return out, nil
			}
		},
		Routes: map[string]providers.RESTRoute{
			"triple_whale.validate_api_key":                      {Method: http.MethodGet, Path: "/users/api-keys/me"},
			"triple_whale.get_summary_page_data":                 {Method: http.MethodPost, Path: "/summary-page/get-data", ForwardInput: true},
			"triple_whale.execute_custom_sql_query":              {Method: http.MethodPost, Path: "/orcabase/api/sql", ForwardInput: true},
			"triple_whale.get_customer_journey_attribution_data": {Method: http.MethodPost, Path: "/attribution/get-orders-with-journeys-v2", ForwardInput: true},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tripleWhaleObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Triple Whale returned invalid %s.", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Triple Whale %s items must be objects.", label)
		}
	}
	return items, nil
}
