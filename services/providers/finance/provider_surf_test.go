package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const surfTestCredentials = `{"apiKey":"surf-secret"}`

func newSurfTestExecutor(t *testing.T, handler http.HandlerFunc) *surfExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSurfExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSurfActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantHeader map[string]string
		wantBody   map[string]any
	}{
		{action: "surf.credit_balance", wantMethod: http.MethodGet, wantPath: "/gateway/v1/me/credit-balance"},
		{action: "surf.dex_token_price", input: map[string]any{"chain": "ethereum", "address": "0xabc", "interval": "1h"}, wantMethod: http.MethodGet, wantPath: "/gateway/v1/dex/token/price", wantQuery: map[string]string{"chain": "ethereum", "address": "0xabc", "interval": "1h"}},
		{action: "surf.polymarket_price_ohlcv", input: map[string]any{"condition_id": "cond-1", "interval": "1h"}, wantMethod: http.MethodGet, wantPath: "/gateway/v1/prediction-market/polymarket/price-ohlcv/cond-1", wantQuery: map[string]string{"interval": "1h"}},
		{action: "surf.onchain_sql", input: map[string]any{"sql": "SELECT 1", "idempotency_key": "idem-1"}, wantMethod: http.MethodPost, wantPath: "/gateway/v1/onchain/sql", wantHeader: map[string]string{"Idempotency-Key": "idem-1"}},
		{action: "surf.onchain_sql_job_create", input: map[string]any{"sql": "SELECT 1"}, wantMethod: http.MethodPost, wantPath: "/gateway/v1/onchain/sql/jobs"},
		{action: "surf.onchain_sql_job_get", input: map[string]any{"job_id": "job-1"}, wantMethod: http.MethodGet, wantPath: "/gateway/v1/onchain/sql/jobs/job-1"},
		{action: "surf.onchain_sql_job_cancel", input: map[string]any{"job_id": "job-1"}, wantMethod: http.MethodDelete, wantPath: "/gateway/v1/onchain/sql/jobs/job-1"},
		{action: "surf.onchain_sql_job_results", input: map[string]any{"job_id": "job-1", "format": "csv"}, wantMethod: http.MethodGet, wantPath: "/gateway/v1/onchain/sql/jobs/job-1/results", wantQuery: map[string]string{"format": "csv"}},
		{action: "surf.research", input: map[string]any{"model": "surf-2.0", "input": "hello"}, wantMethod: http.MethodPost, wantPath: "/gateway/v1/responses", wantBody: map[string]any{"stream": false}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer surf-secret" {
					t.Errorf("Authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				for key, want := range tc.wantHeader {
					if got := r.Header.Get(key); got != want {
						t.Errorf("header[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				if tc.action == "surf.onchain_sql_job_results" {
					if got := r.Header.Get("accept"); got != "text/csv" {
						t.Errorf("accept = %q, want text/csv", got)
					}
					_, _ = w.Write([]byte("col1,col2\n1,2\n"))
					return
				}
				_, _ = w.Write([]byte(`{"data":{"job_id":"job-1","status":"completed"},"credit_balance":10}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: surfTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.action == "surf.onchain_sql_job_results" && record["csv"] != "col1,col2\n1,2\n" {
				t.Fatalf("csv = %v", record["csv"])
			}
			if tc.action == "surf.onchain_sql_job_get" && record["job_id"] != "job-1" {
				t.Fatalf("job_id = %v", record["job_id"])
			}
		})
	}
}

func TestSurfAllActionsRegistered(t *testing.T) {
	t.Parallel()

	if len(surfRoutes) != 128 {
		t.Fatalf("surf routes = %d, want 128", len(surfRoutes))
	}
	for action := range surfRoutes {
		executor := newSurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":{"job_id":"job-1","status":"completed"}}`))
		})
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "surf." + action, Credentials: surfTestCredentials,
		}); err != nil {
			t.Errorf("action surf.%s: %v", action, err)
		}
	}
}

func TestSurfValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"surf-secret rejected"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surf.credit_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surf.credit_balance", Credentials: surfTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "surf-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surf.unknown", Credentials: surfTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	dotPath := newSurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request must not reach upstream")
	})
	_, err = dotPath.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "surf.onchain_sql_job_get", Credentials: surfTestCredentials, Input: map[string]any{"job_id": ".."},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	limited := newSurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"RATE_LIMITED","message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surf.credit_balance", Credentials: surfTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
