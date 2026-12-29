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

const subvisoryTestCredentials = `{"apiKey":"sub-secret"}`

func newSubvisoryTestExecutor(t *testing.T, handler http.HandlerFunc) *subvisoryExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSubvisoryExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSubvisoryActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "subvisory.list_subscriptions", wantMethod: http.MethodGet, wantPath: "/api/v1/subscriptions"},
		{action: "subvisory.create_subscription", input: map[string]any{"name": "Netflix", "cost": 15.99, "autoRenew": true, "categoryId": nil}, wantMethod: http.MethodPost, wantPath: "/api/v1/subscriptions", wantBody: map[string]any{"name": "Netflix", "cost": 15.99, "autoRenew": true, "categoryId": nil}},
		{action: "subvisory.get_subscription", input: map[string]any{"id": "sub-1"}, wantMethod: http.MethodGet, wantPath: "/api/v1/subscriptions/sub-1"},
		{action: "subvisory.update_subscription", input: map[string]any{"id": "sub-1", "status": "active"}, wantMethod: http.MethodPut, wantPath: "/api/v1/subscriptions/sub-1", wantBody: map[string]any{"status": "active"}},
		{action: "subvisory.delete_subscription", input: map[string]any{"id": "sub-1"}, wantMethod: http.MethodDelete, wantPath: "/api/v1/subscriptions/sub-1"},
		{action: "subvisory.list_categories", wantMethod: http.MethodGet, wantPath: "/api/v1/categories"},
		{action: "subvisory.create_category", input: map[string]any{"name": "Media", "color": "#fff"}, wantMethod: http.MethodPost, wantPath: "/api/v1/categories", wantBody: map[string]any{"name": "Media", "color": "#fff"}},
		{action: "subvisory.get_category", input: map[string]any{"id": "cat-1"}, wantMethod: http.MethodGet, wantPath: "/api/v1/categories/cat-1"},
		{action: "subvisory.update_category", input: map[string]any{"id": "cat-1", "sortOrder": 2}, wantMethod: http.MethodPut, wantPath: "/api/v1/categories/cat-1", wantBody: map[string]any{"sortOrder": float64(2)}},
		{action: "subvisory.delete_category", input: map[string]any{"id": "cat-1"}, wantMethod: http.MethodDelete, wantPath: "/api/v1/categories/cat-1"},
		{action: "subvisory.list_payment_methods", wantMethod: http.MethodGet, wantPath: "/api/v1/payment-methods"},
		{action: "subvisory.create_payment_method", input: map[string]any{"label": "Visa", "type": "card"}, wantMethod: http.MethodPost, wantPath: "/api/v1/payment-methods", wantBody: map[string]any{"label": "Visa", "type": "card"}},
		{action: "subvisory.get_payment_method", input: map[string]any{"id": "pm-1"}, wantMethod: http.MethodGet, wantPath: "/api/v1/payment-methods/pm-1"},
		{action: "subvisory.update_payment_method", input: map[string]any{"id": "pm-1", "label": "Visa 2"}, wantMethod: http.MethodPut, wantPath: "/api/v1/payment-methods/pm-1", wantBody: map[string]any{"label": "Visa 2"}},
		{action: "subvisory.delete_payment_method", input: map[string]any{"id": "pm-1"}, wantMethod: http.MethodDelete, wantPath: "/api/v1/payment-methods/pm-1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSubvisoryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("X-API-Key"); got != "sub-secret" {
					t.Errorf("X-API-Key = %q", got)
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
					if _, ok := body["id"]; ok {
						t.Errorf("body must omit id")
					}
				}
				_, _ = w.Write([]byte(`{"success":true,"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: subvisoryTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if record, ok := out.(map[string]any); !ok || record["success"] != true {
				t.Fatalf("output = %v", out)
			}
		})
	}
}

func TestSubvisoryValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSubvisoryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"sub-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "subvisory.list_subscriptions", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "subvisory.get_subscription", Credentials: subvisoryTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "subvisory.list_subscriptions", Credentials: subvisoryTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sub-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "subvisory.unknown", Credentials: subvisoryTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSubvisoryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "subvisory.list_subscriptions", Credentials: subvisoryTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
