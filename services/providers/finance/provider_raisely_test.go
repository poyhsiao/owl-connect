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

const raiselyTestCredentials = `{"apiKey":"raisely-secret"}`

func newRaiselyTestExecutor(t *testing.T, handler http.HandlerFunc) *raiselyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRaiselyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRaiselyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
		list   bool
	}{
		{"raisely.list_campaigns", map[string]any{"query": "summer"}, http.MethodGet, "/campaigns", "campaigns", true},
		{"raisely.get_campaign", map[string]any{"campaign": "summer-2026"}, http.MethodGet, "/campaigns/summer-2026", "campaign", false},
		{"raisely.list_profiles", map[string]any{"campaign": "summer-2026", "limit": 5}, http.MethodGet, "/profiles", "profiles", true},
		{"raisely.get_profile", map[string]any{"profilePath": "abc"}, http.MethodGet, "/profiles/abc", "profile", false},
		{"raisely.list_webhooks", map[string]any{"campaign": "summer-2026"}, http.MethodGet, "/webhooks", "webhooks", true},
		{"raisely.create_webhook", map[string]any{"campaignUuid": "c1", "url": "https://example.com", "events": []any{"donation"}}, http.MethodPost, "/webhooks", "webhook", false},
		{"raisely.update_webhook", map[string]any{"webhookId": "w1", "url": "https://example.org"}, http.MethodPatch, "/webhooks/w1", "webhook", false},
		{"raisely.delete_webhook", map[string]any{"webhookId": "w1"}, http.MethodDelete, "/webhooks/w1", "webhook", false},
	}

	for _, tc := range cases {
		executor := newRaiselyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("Authorization") != "Bearer raisely-secret" {
				t.Errorf("%s: missing auth", tc.action)
			}
			if tc.action == "raisely.list_campaigns" && r.URL.Query().Get("q") != "summer" {
				t.Errorf("query q = %q", r.URL.Query().Get("q"))
			}
			if tc.action == "raisely.create_webhook" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				data, _ := body["data"].(map[string]any)
				if data["campaignUuid"] != "c1" {
					t.Errorf("create_webhook body = %#v", body)
				}
			}
			w.Header().Set("content-type", "application/json")
			if tc.list {
				_, _ = w.Write([]byte(`{"data":[{"uuid":"x"}],"pagination":{"total":1}}`))
			} else {
				_, _ = w.Write([]byte(`{"data":{"uuid":"x"}}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: raiselyTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if _, ok := record[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRaiselyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRaiselyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/campaigns" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"invalid raisely-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raisely.list_campaigns", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raisely.list_profiles", Credentials: raiselyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raisely.update_webhook", Credentials: raiselyTestCredentials, Input: map[string]any{"webhookId": "w1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raisely.list_campaigns", Credentials: raiselyTestCredentials})
	if err == nil || strings.Contains(err.Error(), "raisely-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raisely.unknown", Credentials: raiselyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
