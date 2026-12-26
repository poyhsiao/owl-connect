package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const revenuecatTestCredentials = `{"apiKey":"rc-secret"}`

func newRevenuecatTestExecutor(t *testing.T, handler http.HandlerFunc) *revenuecatExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRevenuecatExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRevenuecatActions(t *testing.T) {
	t.Parallel()

	base := map[string]any{"projectId": "proj1"}
	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		wrap      bool
	}{
		{action: "revenuecat.list_projects", input: map[string]any{"limit": float64(10)}, wantPath: "/v2/projects", wantQuery: map[string]string{"limit": "10"}},
		{action: "revenuecat.list_customers", input: base, wantPath: "/v2/projects/proj1/customers"},
		{action: "revenuecat.get_customer", input: map[string]any{"projectId": "proj1", "customerId": "c1", "expand": []any{"subscriptions"}}, wantPath: "/v2/projects/proj1/customers/c1", wantQuery: map[string]string{"expand": "subscriptions"}, wrap: true},
		{action: "revenuecat.list_customer_subscriptions", input: map[string]any{"projectId": "proj1", "customerId": "c1"}, wantPath: "/v2/projects/proj1/customers/c1/subscriptions"},
		{action: "revenuecat.get_subscription", input: map[string]any{"projectId": "proj1", "subscriptionId": "s1"}, wantPath: "/v2/projects/proj1/subscriptions/s1", wrap: true},
		{action: "revenuecat.search_subscriptions", input: map[string]any{"projectId": "proj1", "storeSubscriptionIdentifier": "ios-1"}, wantPath: "/v2/projects/proj1/subscriptions", wantQuery: map[string]string{"store_subscription_identifier": "ios-1"}},
		{action: "revenuecat.list_customer_active_entitlements", input: map[string]any{"projectId": "proj1", "customerId": "c1"}, wantPath: "/v2/projects/proj1/customers/c1/active_entitlements"},
		{action: "revenuecat.list_entitlements", input: base, wantPath: "/v2/projects/proj1/entitlements"},
		{action: "revenuecat.list_offerings", input: base, wantPath: "/v2/projects/proj1/offerings"},
		{action: "revenuecat.list_products", input: base, wantPath: "/v2/projects/proj1/products"},
		{action: "revenuecat.get_overview_metrics", input: base, wantPath: "/v2/projects/proj1/metrics/overview", wrap: true},
		{action: "revenuecat.get_revenue_metric", input: map[string]any{"projectId": "proj1", "startDate": "2026-01-01", "endDate": "2026-02-01"}, wantPath: "/v2/projects/proj1/metrics/revenue", wantQuery: map[string]string{"start_date": "2026-01-01", "end_date": "2026-02-01"}, wrap: true},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRevenuecatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer rc-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wrap {
					_, _ = w.Write([]byte(`{"id":"item-1"}`))
					return
				}
				_, _ = w.Write([]byte(`{"object":"list","items":[],"next_page":null,"url":"https://api.revenuecat.com/list"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: revenuecatTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestRevenuecatValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRevenuecatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"rc-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "revenuecat.list_projects", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "revenuecat.get_customer", Credentials: revenuecatTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "revenuecat.search_subscriptions", Credentials: revenuecatTestCredentials, Input: map[string]any{"projectId": "p"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "revenuecat.list_projects", Credentials: revenuecatTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "revenuecat.unknown", Credentials: revenuecatTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
