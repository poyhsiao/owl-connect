package finance

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

func TestAlphaVantageExecutorActions(t *testing.T) {
	t.Parallel()

	var requests []url.Values
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Query())
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewAlphaVantageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	run := func(action string, input map[string]any) (any, error) {
		return executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
	}

	// search_symbols normalizes the best matches.
	body = `{"bestMatches":[{"1. symbol":"IBM","2. name":"IBM","3. type":"Equity","4. region":"US","5. marketOpen":"09:30","6. marketClose":"16:00","7. timezone":"UTC-04","8. currency":"USD","9. matchScore":"1.0"}]}`
	out, err := run("alpha_vantage.search_symbols", map[string]any{"keywords": "ibm"})
	if err != nil {
		t.Fatalf("search_symbols: %v", err)
	}
	matches := out.(map[string]any)["matches"].([]any)
	if len(matches) != 1 || matches[0].(map[string]any)["symbol"] != "IBM" {
		t.Fatalf("matches = %#v", matches)
	}
	if got := requests[0]; got.Get("function") != "SYMBOL_SEARCH" || got.Get("keywords") != "ibm" || got.Get("apikey") != "secret" {
		t.Fatalf("search query = %v", got)
	}

	// get_global_quote normalizes the quote block.
	body = `{"Global Quote":{"01. symbol":"IBM","02. open":"1","03. high":"2","04. low":"0.5","05. price":"1.5","06. volume":"100","07. latest trading day":"2026-01-02","08. previous close":"1.4","09. change":"0.1","10. change percent":"7.1%"}}`
	out, err = run("alpha_vantage.get_global_quote", map[string]any{"symbol": "IBM"})
	if err != nil {
		t.Fatalf("get_global_quote: %v", err)
	}
	if quote := out.(map[string]any); quote["price"] != "1.5" || quote["latestTradingDay"] != "2026-01-02" {
		t.Fatalf("quote = %#v", quote)
	}

	// get_daily_time_series keeps the date order of the JSON object.
	body = `{"Meta Data":{"1. Information":"Daily Prices","2. Symbol":"IBM","3. Last Refreshed":"2026-01-02","4. Output Size":"Compact","5. Time Zone":"US/Eastern"},"Time Series (Daily)":{"2026-01-02":{"1. open":"1","2. high":"2","3. low":"0.5","4. close":"1.5","5. volume":"100"},"2026-01-01":{"1. open":"1","2. high":"2","3. low":"0.5","4. close":"1.5","5. volume":"90"}}}`
	out, err = run("alpha_vantage.get_daily_time_series", map[string]any{"symbol": "IBM", "outputSize": "compact"})
	if err != nil {
		t.Fatalf("get_daily_time_series: %v", err)
	}
	series := out.(map[string]any)
	values := series["values"].([]any)
	if len(values) != 2 || values[0].(map[string]any)["timestamp"] != "2026-01-02" || values[1].(map[string]any)["timestamp"] != "2026-01-01" {
		t.Fatalf("values = %#v", values)
	}
	if meta := series["meta"].(map[string]any); meta["outputSize"] != "Compact" || meta["seriesType"] != "daily" {
		t.Fatalf("meta = %#v", meta)
	}
	if got := requests[2]; got.Get("function") != "TIME_SERIES_DAILY" || got.Get("outputsize") != "compact" {
		t.Fatalf("daily query = %v", got)
	}

	// get_market_status normalizes each market row.
	body = `{"endpoint":"Market Status","markets":[{"market_type":"Equity","region":"US","primary_exchanges":"NASDAQ","local_open":"09:30","local_close":"16:00","current_status":"open","notes":""}]}`
	out, err = run("alpha_vantage.get_market_status", nil)
	if err != nil {
		t.Fatalf("get_market_status: %v", err)
	}
	market := out.(map[string]any)["markets"].([]any)[0].(map[string]any)
	if market["marketType"] != "Equity" || market["notes"] != "" {
		t.Fatalf("market = %#v", market)
	}

	// A raw JSON function is wrapped in data.
	body = `{"Meta Data":{"1. Information":"Forex"}}`
	out, err = run("alpha_vantage.get_fx_daily", map[string]any{"fromSymbol": "EUR", "toSymbol": "USD"})
	if err != nil {
		t.Fatalf("get_fx_daily: %v", err)
	}
	if data := out.(map[string]any)["data"].(map[string]any); data["Meta Data"] == nil {
		t.Fatalf("data = %#v", data)
	}

	// CSV endpoints return raw text.
	body = "symbol,name,exchange\nIBM,IBM,NYSE\n"
	out, err = run("alpha_vantage.get_listing_status", map[string]any{"state": "active"})
	if err != nil {
		t.Fatalf("get_listing_status: %v", err)
	}
	if data := out.(map[string]any)["data"]; data != body {
		t.Fatalf("data = %#v", data)
	}

	// call_official_function forwards free-form parameters, dropping function,
	// apikey and null values.
	body = `{"ok":true}`
	if _, err := run("alpha_vantage.call_official_function", map[string]any{
		"functionName": "TIME_SERIES_DAILY",
		"parameters": map[string]any{
			"symbol":   "IBM",
			"function": "IGNORED",
			"apikey":   "IGNORED",
			"limit":    5,
			"flag":     true,
			"skip":     nil,
		},
	}); err != nil {
		t.Fatalf("call_official_function: %v", err)
	}
	if got := requests[6]; got.Get("function") != "TIME_SERIES_DAILY" || got.Get("symbol") != "IBM" ||
		got.Get("limit") != "5" || got.Get("flag") != "true" || got.Has("skip") || len(got["apikey"]) != 1 {
		t.Fatalf("official query = %v", got)
	}

	// Invalid input is rejected before the upstream call.
	before := len(requests)
	for _, testCase := range []struct {
		action string
		input  map[string]any
	}{
		{"alpha_vantage.search_symbols", map[string]any{}},
		{"alpha_vantage.get_global_quote", map[string]any{}},
		{"alpha_vantage.get_news_sentiment", map[string]any{"limit": 1001}},
		{"alpha_vantage.call_official_function", map[string]any{"functionName": "OVERVIEW", "parameters": "nope"}},
	} {
		_, err := run(testCase.action, testCase.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	// An empty global quote means the symbol has no quote.
	body = `{"Global Quote":{}}`
	_, err = run("alpha_vantage.get_global_quote", map[string]any{"symbol": "NOPE"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	// An "invalid api call" message is invalid input too.
	body = `{"Error Message":"Invalid API call. Please retry or visit the documentation."}`
	_, err = run("alpha_vantage.get_company_overview", map[string]any{"symbol": "NOPE"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if len(requests) != before+2 {
		t.Fatalf("unexpected upstream calls: %d", len(requests)-before)
	}

	// Upstream failures map onto the runtime conventions.
	status, body = http.StatusInternalServerError, `{"Information":"Something went wrong"}`
	_, err = run("alpha_vantage.get_top_gainers_losers", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	status, body = http.StatusOK, `{"Note":"Thank you for using Alpha Vantage! Our standard API rate limit is 25 requests per day."}`
	_, err = run("alpha_vantage.get_top_gainers_losers", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	status, body = http.StatusOK, `{"Information":"The apikey is invalid or missing."}`
	_, err = run("alpha_vantage.get_top_gainers_losers", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	// Missing or malformed credentials are credential errors.
	for _, credential := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "alpha_vantage.get_top_gainers_losers", Credentials: credential})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	// Unknown actions are indistinguishable from nonexistent ones.
	_, err = run("alpha_vantage.nope", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAlphaVantageProxyInjectsAPIKeyQuery(t *testing.T) {
	t.Parallel()

	var query url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()
	proxy := NewAlphaVantageProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	if _, err := proxy.Proxy(ctx, contract.ProxyRequest{
		Path:        "/query",
		Query:       map[string][]string{"function": {"OVERVIEW"}},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if query.Get("apikey") != "secret" || query.Get("function") != "OVERVIEW" {
		t.Fatalf("query = %v", query)
	}
}
