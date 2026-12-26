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

const sumupTestCredentials = `{"apiKey":"sumup-secret"}`

func newSumupTestExecutor(t *testing.T, handler http.HandlerFunc) *sumupExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSumupExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSumupActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
		wantKey    string
	}{
		{action: "sumup.create_customer", input: map[string]any{"personal_details": map[string]any{"name": "Ada"}}, wantMethod: http.MethodPost, wantPath: "/v0.1/customers", wantBody: map[string]any{"personal_details": map[string]any{"name": "Ada"}}, wantKey: "customer"},
		{action: "sumup.get_customer", input: map[string]any{"customer_id": "c1"}, wantMethod: http.MethodGet, wantPath: "/v0.1/customers/c1", wantKey: "customer"},
		{action: "sumup.update_customer", input: map[string]any{"customer_id": "c1", "personal_details": map[string]any{"name": "Ada 2"}}, wantMethod: http.MethodPut, wantPath: "/v0.1/customers/c1", wantBody: map[string]any{"personal_details": map[string]any{"name": "Ada 2"}}, wantKey: "customer"},
		{action: "sumup.list_payment_instruments", input: map[string]any{"customer_id": "c1"}, wantMethod: http.MethodGet, wantPath: "/v0.1/customers/c1/payment-instruments", wantKey: "payment_instruments"},
		{action: "sumup.create_checkout", input: map[string]any{"amount": 100}, wantMethod: http.MethodPost, wantPath: "/v0.1/checkouts", wantKey: "checkout"},
		{action: "sumup.get_checkout", input: map[string]any{"checkout_id": "co1"}, wantMethod: http.MethodGet, wantPath: "/v0.1/checkouts/co1", wantKey: "checkout"},
		{action: "sumup.list_checkouts", input: map[string]any{"limit": 10}, wantMethod: http.MethodGet, wantPath: "/v0.1/checkouts", wantQuery: "limit=10", wantKey: "checkouts"},
		{action: "sumup.deactivate_checkout", input: map[string]any{"checkout_id": "co1"}, wantMethod: http.MethodDelete, wantPath: "/v0.1/checkouts/co1", wantKey: "checkout"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSumupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sumup-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if _, ok := body[key]; !ok {
							t.Errorf("body missing %s: %v", key, body)
						} else if fmtValue(body[key]) != fmtValue(want) {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"id":"1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sumupTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %s", out, tc.wantKey)
			}
		})
	}
}

func fmtValue(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func TestSumupValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSumupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sumup-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sumup.list_checkouts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sumup.get_customer", Credentials: sumupTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sumup.list_checkouts", Credentials: sumupTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sumup-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sumup.unknown", Credentials: sumupTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSumupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sumup.list_checkouts", Credentials: sumupTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
