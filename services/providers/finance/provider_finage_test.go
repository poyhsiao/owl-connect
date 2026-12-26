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

func finageTestExecutor(t *testing.T, handler http.HandlerFunc) *finageExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFinageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func finageExecute(executor *finageExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFinageExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  map[string]string
		out    string
	}{
		{"finage.list_stock_symbols", map[string]any{"page": 1, "search": "AA"}, "/symbol-list/us-stock", map[string]string{"page": "1", "search": "AA"}, `{"page":1,"symbols":[{"symbol":"AAPL","name":"Apple"}]}`},
		{"finage.get_last_quote", map[string]any{"symbol": "AAPL"}, "/last/stock/AAPL", nil, `{"symbol":"AAPL","ask":101,"bid":100,"asize":10,"bsize":20,"timestamp":1700000000}`},
		{"finage.get_last_trade", map[string]any{"symbol": "AAPL"}, "/last/trade/stock/AAPL", nil, `{"symbol":"AAPL","price":100.5,"size":5,"timestamp":1700000000}`},
		{"finage.get_aggregates", map[string]any{"symbol": "AAPL", "multiplier": 1, "timespan": "day", "dateFrom": "2024-01-01", "dateTo": "2024-01-02", "limit": 10}, "/agg/stock/AAPL/1/day/2024-01-01/2024-01-02", map[string]string{"limit": "10"}, `{"symbol":"AAPL","results":[{"o":1,"h":2,"l":0.5,"c":1.5,"v":100,"t":1700000000}]}`},
		{"finage.get_previous_close", map[string]any{"symbol": "AAPL"}, "/agg/stock/prev-close/AAPL", nil, `{"symbol":"AAPL","results":[{"o":1,"h":2,"l":0.5,"c":1.5,"v":100,"t":1700000000}]}`},
		{"finage.get_snapshot", map[string]any{"symbols": []any{"AAPL", "MSFT"}, "includeQuotes": true}, "/snapshot/stock", map[string]string{"symbols": "AAPL,MSFT", "quotes": "true", "trades": "false"}, `{"totalResults":1,"lastQuotes":[{"s":"AAPL","a":101,"b":100,"asz":10,"bsz":20,"t":1700000000}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path string
			var query url.Values
			executor := finageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query = r.Method, r.URL.Path, r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.out))
			})

			out, err := finageExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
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
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFinageExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := finageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"finage.unknown", nil, contract.ErrActionNotFound.Code},
		{"finage.get_last_quote", nil, contract.ErrInvalidInput.Code},
		{"finage.get_last_trade", nil, contract.ErrInvalidInput.Code},
		{"finage.get_previous_close", nil, contract.ErrInvalidInput.Code},
		{"finage.get_aggregates", map[string]any{"symbol": "AAPL"}, contract.ErrInvalidInput.Code},
		{"finage.get_aggregates", map[string]any{"symbol": "AAPL", "multiplier": 1, "timespan": "day", "dateFrom": "2024-02-01", "dateTo": "2024-01-01"}, contract.ErrInvalidInput.Code},
		{"finage.get_snapshot", map[string]any{"symbols": []any{}}, contract.ErrInvalidInput.Code},
		{"finage.get_snapshot", map[string]any{"symbols": []any{"AAPL"}, "includeQuotes": false, "includeTrades": false}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := finageExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFinageExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := finageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"error":"invalid secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := finageExecute(executor, "finage.get_last_quote", map[string]any{"symbol": "AAPL"}, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := finageExecute(executor, "finage.get_last_quote", map[string]any{"symbol": "AAPL"}, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := finageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limit exceeded"}`))
	})
	_, err = finageExecute(rateLimited, "finage.get_last_quote", map[string]any{"symbol": "AAPL"}, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
