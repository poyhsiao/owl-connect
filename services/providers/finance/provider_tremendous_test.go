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

const tremendousTestCredentials = `{"apiKey":"tremendous-secret"}`

func newTremendousTestExecutor(t *testing.T, handler http.HandlerFunc) *tremendousExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTremendousExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTremendousActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		list     bool
	}{
		{"tremendous.list_products", map[string]any{"country": "US"}, http.MethodGet, "/products", true},
		{"tremendous.get_product", map[string]any{"id": "p1"}, http.MethodGet, "/products/p1", false},
		{"tremendous.list_campaigns", nil, http.MethodGet, "/campaigns", true},
		{"tremendous.get_campaign", map[string]any{"id": "c1"}, http.MethodGet, "/campaigns/c1", false},
		{"tremendous.list_funding_sources", nil, http.MethodGet, "/funding_sources", true},
		{"tremendous.get_funding_source", map[string]any{"id": "f1"}, http.MethodGet, "/funding_sources/f1", false},
		{"tremendous.list_organizations", nil, http.MethodGet, "/organizations", true},
		{"tremendous.list_orders", map[string]any{"campaignId": "c1"}, http.MethodGet, "/orders", true},
		{"tremendous.get_order", map[string]any{"id": "o1"}, http.MethodGet, "/orders/o1", false},
		{"tremendous.create_order", map[string]any{"fundingSourceId": "f1", "externalId": "ext1"}, http.MethodPost, "/orders", false},
		{"tremendous.list_rewards", nil, http.MethodGet, "/rewards", true},
		{"tremendous.get_reward", map[string]any{"id": "r1"}, http.MethodGet, "/rewards/r1", false},
		{"tremendous.generate_reward_link", map[string]any{"id": "r1"}, http.MethodPost, "/rewards/r1/generate_link", false},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTremendousTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tremendous-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "tremendous.list_orders" && r.URL.Query().Get("campaign_id") != "c1" {
					t.Errorf("campaign_id = %q", r.URL.Query().Get("campaign_id"))
				}
				if tc.action == "tremendous.create_order" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					payment, _ := body["payment"].(map[string]any)
					if body["external_id"] != "ext1" || payment["funding_source_id"] != "f1" {
						t.Errorf("body = %v", body)
					}
				}
				if tc.list {
					_, _ = w.Write([]byte(`{"products":[{"id":"p1"}],"campaigns":[{"id":"c1"}],"funding_sources":[{"id":"f1"}],"organizations":[{"id":"o1"}],"orders":[{"id":"o1"}],"rewards":[{"id":"r1"}],"total_count":1}`))
				} else {
					_, _ = w.Write([]byte(`{"product":{"id":"p1"},"campaign":{"id":"c1"},"funding_source":{"id":"f1"},"order":{"id":"o1"},"reward":{"id":"r1"}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tremendousTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if _, ok := record["raw"]; !ok {
				t.Fatalf("missing raw in %v", record)
			}
		})
	}
}

func TestTremendousValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTremendousTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tremendous-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tremendous.list_organizations", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tremendous.get_order", Credentials: tremendousTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tremendous.create_order", Credentials: tremendousTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tremendous.list_organizations", Credentials: tremendousTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tremendous-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tremendous.unknown", Credentials: tremendousTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
