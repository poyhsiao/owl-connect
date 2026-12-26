package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const recruiteeTestCredentials = `{"apiKey":"recruitee-secret","companyId":"acme"}`

func newRecruiteeTestExecutor(t *testing.T, handler http.HandlerFunc) *recruiteeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRecruiteeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRecruiteeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
	}{
		{"recruitee.list_offers", nil, http.MethodGet, "/c/acme/offers", "offers"},
		{"recruitee.get_offer", map[string]any{"offerId": "o1"}, http.MethodGet, "/c/acme/offers/o1", "offer"},
		{"recruitee.search_candidates", map[string]any{"limit": 5}, http.MethodGet, "/c/acme/search/new/candidates", "candidates"},
		{"recruitee.create_candidate", map[string]any{"name": "Jane", "offerId": 7}, http.MethodPost, "/c/acme/candidates", "candidate"},
	}

	for _, tc := range cases {
		executor := newRecruiteeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("Authorization") != "Bearer recruitee-secret" {
				t.Errorf("%s: missing auth", tc.action)
			}
			if tc.action == "recruitee.create_candidate" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				candidate, _ := body["candidate"].(map[string]any)
				if candidate["name"] != "Jane" || body["offer_id"] != float64(7) {
					t.Errorf("create_candidate body = %#v", body)
				}
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"offers":[{"id":1}],"offer":{"id":1},"hits":[{"id":1}],"total":1,"candidate":{"id":1},"references":[]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: recruiteeTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRecruiteeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRecruiteeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid recruitee-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitee.list_offers", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitee.create_candidate", Credentials: recruiteeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitee.list_offers", Credentials: recruiteeTestCredentials})
	if err == nil || strings.Contains(err.Error(), "recruitee-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruitee.unknown", Credentials: recruiteeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
