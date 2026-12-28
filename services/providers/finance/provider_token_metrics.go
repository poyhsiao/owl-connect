package finance

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const tokenMetricsBaseURL = "https://api.tokenmetrics.com/v2"

type tokenMetricsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTokenMetricsExecutor() *tokenMetricsExecutor {
	return &tokenMetricsExecutor{client: http.DefaultClient, baseURL: tokenMetricsBaseURL}
}

func (e *tokenMetricsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Token Metrics",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				for _, key := range []string{"message", "error"} {
					if message, ok := record[key].(string); ok && message != "" {
						return message
					}
				}
				if nested, ok := record["error"].(map[string]any); ok {
					if message, ok := nested["message"].(string); ok && message != "" {
						return message
					}
				}
			}
			return "Token Metrics request failed with HTTP " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Token Metrics returned an invalid response.")
			}
			if message := tokenMetricsErrorMessage(record); message != "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
			}
			return record, nil
		},
		Routes: map[string]providers.RESTRoute{
			"token_metrics.list_tokens": {
				Path: "/tokens",
				Query: []string{
					"token_id", "token_name", "symbol", "slug", "category", "exchange",
					"marketcap", "volume", "fdv", "blockchain_address", "expand", "page", "limit",
				},
			},
			"token_metrics.get_prices":                 {Path: "/price", Query: []string{"token_id"}},
			"token_metrics.list_top_market_cap_tokens": {Path: "/top-market-cap-tokens", Query: []string{"top_k", "page", "expand"}},
			"token_metrics.list_trading_signals": {
				Path: "/trading-signals",
				Query: []string{
					"token_id", "symbol", "category", "exchange", "marketcap", "volume", "fdv",
					"startDate", "endDate", "signal", "page", "limit",
				},
			},
			"token_metrics.list_hourly_ohlcv": {Path: "/hourly-ohlcv", Query: []string{"token_id", "token_name", "symbol", "startDate", "endDate", "page", "limit"}},
			"token_metrics.list_daily_ohlcv":  {Path: "/daily-ohlcv", Query: []string{"token_id", "token_name", "symbol", "startDate", "endDate", "page", "limit"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tokenMetricsErrorMessage(record map[string]any) string {
	if record["success"] == false || record["error"] != nil {
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if message, ok := record["error"].(string); ok && message != "" {
			return message
		}
		if nested, ok := record["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && message != "" {
				return message
			}
		}
		return "Token Metrics returned an error response"
	}
	return ""
}
