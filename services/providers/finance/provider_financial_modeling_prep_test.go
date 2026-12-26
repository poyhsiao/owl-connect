package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fmpTestExecutor(t *testing.T, handler http.HandlerFunc) *fmpExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFinancialModelingPrepExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fmpExecute(executor *fmpExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFinancialModelingPrepExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
		query  map[string]string
	}{
		{"financial_modeling_prep.search_symbols", map[string]any{"query": "AAPL"}, "/search-symbol", "results", nil},
		{"financial_modeling_prep.search_names", map[string]any{"query": "Apple"}, "/search-name", "results", nil},
		{"financial_modeling_prep.search_company_screener", map[string]any{"sector": "Technology", "limit": 5}, "/company-screener", "companies", nil},
		{"financial_modeling_prep.list_directory", map[string]any{"type": "stocks"}, "/stock-list", "items", nil},
		{"financial_modeling_prep.get_quote", map[string]any{"symbol": "AAPL"}, "/quote", "quote", nil},
		{"financial_modeling_prep.get_quote_short", map[string]any{"symbol": "AAPL"}, "/quote-short", "quote", nil},
		{"financial_modeling_prep.get_asset_quote", map[string]any{"assetType": "crypto", "symbol": "BTCUSD"}, "/batch-crypto-quotes", "quote", nil},
		{"financial_modeling_prep.get_historical_prices", map[string]any{"symbol": "AAPL"}, "/historical-price-eod/full", "historical", nil},
		{"financial_modeling_prep.get_intraday_prices", map[string]any{"interval": "1min", "symbol": "AAPL"}, "/historical-chart/1min", "prices", nil},
		{"financial_modeling_prep.get_company_profile", map[string]any{"symbol": "AAPL"}, "/profile", "profile", nil},
		{"financial_modeling_prep.get_company_profile_by_cik", map[string]any{"cik": "0000320193"}, "/profile-cik", "profiles", nil},
		{"financial_modeling_prep.get_company_peers", map[string]any{"symbol": "AAPL"}, "/stock-peers", "peers", nil},
		{"financial_modeling_prep.get_company_executives", map[string]any{"symbol": "AAPL"}, "/key-executives", "executives", nil},
		{"financial_modeling_prep.get_company_notes", map[string]any{"symbol": "AAPL"}, "/company-notes", "notes", nil},
		{"financial_modeling_prep.get_market_cap", map[string]any{"symbol": "AAPL"}, "/market-capitalization", "rows", nil},
		{"financial_modeling_prep.get_shares_float", map[string]any{"symbol": "AAPL"}, "/shares-float", "rows", nil},
		{"financial_modeling_prep.get_income_statement", map[string]any{"symbol": "AAPL", "period": "annual"}, "/income-statement", "statements", map[string]string{"period": "annual"}},
		{"financial_modeling_prep.get_balance_sheet_statement", map[string]any{"symbol": "AAPL"}, "/balance-sheet-statement", "statements", nil},
		{"financial_modeling_prep.get_cash_flow_statement", map[string]any{"symbol": "AAPL"}, "/cash-flow-statement", "statements", nil},
		{"financial_modeling_prep.get_financial_statement_growth", map[string]any{"statementType": "income", "symbol": "AAPL"}, "/income-statement-growth", "rows", nil},
		{"financial_modeling_prep.get_financial_ratios", map[string]any{"symbol": "AAPL"}, "/ratios", "ratios", nil},
		{"financial_modeling_prep.get_key_metrics", map[string]any{"symbol": "AAPL"}, "/key-metrics", "metrics", nil},
		{"financial_modeling_prep.get_financial_scores", map[string]any{"symbol": "AAPL"}, "/financial-scores", "scores", nil},
		{"financial_modeling_prep.get_enterprise_values", map[string]any{"symbol": "AAPL"}, "/enterprise-values", "values", nil},
		{"financial_modeling_prep.get_dcf", map[string]any{"symbol": "AAPL"}, "/discounted-cash-flow", "valuations", nil},
		{"financial_modeling_prep.get_market_movers", map[string]any{"type": "gainers"}, "/biggest-gainers", "movers", nil},
		{"financial_modeling_prep.get_market_performance", map[string]any{"type": "sector_performance"}, "/sector-performance-snapshot", "rows", nil},
		{"financial_modeling_prep.get_news", map[string]any{"type": "general"}, "/news/general-latest", "news", nil},
		{"financial_modeling_prep.get_news", map[string]any{"type": "stock", "symbols": "AAPL"}, "/news/stock", "news", map[string]string{"symbols": "AAPL"}},
		{"financial_modeling_prep.get_calendar", map[string]any{"type": "earnings"}, "/earnings-calendar", "events", nil},
		{"financial_modeling_prep.get_economic_indicators", map[string]any{"name": "GDP"}, "/economic-indicators", "indicators", nil},
		{"financial_modeling_prep.get_analyst_estimates", map[string]any{"symbol": "AAPL"}, "/analyst-estimates", "estimates", nil},
		{"financial_modeling_prep.get_ratings", map[string]any{"type": "grades", "symbol": "AAPL"}, "/grades", "ratings", nil},
		{"financial_modeling_prep.get_insider_trades", nil, "/insider-trading/latest", "trades", nil},
		{"financial_modeling_prep.get_insider_trades", map[string]any{"symbol": "AAPL"}, "/insider-trading/search", "trades", nil},
		{"financial_modeling_prep.get_congressional_trades", map[string]any{"chamber": "senate", "symbol": "AAPL"}, "/senate-trades", "trades", nil},
		{"financial_modeling_prep.get_sec_filings", nil, "/latest-filings", "filings", nil},
		{"financial_modeling_prep.get_sec_filings", map[string]any{"cik": "123"}, "/sec-filings-search/cik", "filings", nil},
		{"financial_modeling_prep.get_etf_holdings", map[string]any{"symbol": "SPY"}, "/etf/holdings", "holdings", nil},
		{"financial_modeling_prep.get_technical_indicator", map[string]any{"indicator": "sma", "symbol": "AAPL"}, "/technical-indicators/sma", "values", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action+"_"+tc.path, func(t *testing.T) {
			var method, path string
			var query url.Values
			executor := fmpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query = r.Method, r.URL.Path, r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`[{"symbol":"AAPL","name":"Apple","currency":"USD","stockExchange":"NASDAQ","exchangeShortName":"NASDAQ","price":100,"change":1,"date":"2024-01-01","open":99,"high":101,"low":98,"close":100,"adjClose":100,"volume":1000}]`))
			})

			out, err := fmpExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != http.MethodGet || path != tc.path || query.Get("apikey") != "secret" {
				t.Fatalf("request = %s %s apikey=%q", method, path, query.Get("apikey"))
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.key] == nil {
				t.Fatalf("output missing %s: %#v", tc.key, out)
			}
		})
	}
}

func TestFinancialModelingPrepExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := fmpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"financial_modeling_prep.unknown", nil, contract.ErrActionNotFound.Code},
		{"financial_modeling_prep.get_quote", nil, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_income_statement", map[string]any{"symbol": "AAPL", "period": "monthly"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.list_directory", map[string]any{"type": "unknown"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_asset_quote", map[string]any{"assetType": "bond", "symbol": "AAPL"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_intraday_prices", map[string]any{"interval": "2min", "symbol": "AAPL"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_market_movers", map[string]any{"type": "unknown"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_news", map[string]any{"type": "unknown"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_ratings", map[string]any{"type": "unknown", "symbol": "AAPL"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_congressional_trades", map[string]any{"chamber": "unknown"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.get_technical_indicator", map[string]any{"indicator": "unknown", "symbol": "AAPL"}, contract.ErrInvalidInput.Code},
		{"financial_modeling_prep.search_symbols", nil, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := fmpExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFinancialModelingPrepExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := fmpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"Error Message":"invalid secret apikey"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := fmpExecute(executor, "financial_modeling_prep.get_quote", map[string]any{"symbol": "AAPL"}, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := fmpExecute(executor, "financial_modeling_prep.get_quote", map[string]any{"symbol": "AAPL"}, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := fmpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rate limit exceeded"}`))
	})
	_, err = fmpExecute(rateLimited, "financial_modeling_prep.get_quote", map[string]any{"symbol": "AAPL"}, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
