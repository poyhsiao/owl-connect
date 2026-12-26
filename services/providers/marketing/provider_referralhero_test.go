package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const referralheroTestCredentials = `{"apiKey":"referralhero-secret"}`

func newReferralheroTestExecutor(t *testing.T, handler http.HandlerFunc) *referralheroExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewReferralheroExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestReferralheroActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
	}{
		{"referralhero.create_list", map[string]any{"name": "Launch"}, http.MethodPost, "/lists", "data"},
		{"referralhero.list_lists", map[string]any{"page": 1}, http.MethodGet, "/lists", "lists"},
		{"referralhero.get_leaderboard", map[string]any{"campaignId": 12, "count": 5}, http.MethodGet, "/lists/12/leaderboard", "ranking"},
		{"referralhero.list_rewards", map[string]any{"campaignId": 12}, http.MethodGet, "/lists/12/bonuses", "rewards"},
		{"referralhero.add_subscriber", map[string]any{"campaignId": 12, "email": "a@b.com"}, http.MethodPost, "/lists/12/subscribers", "data"},
		{"referralhero.list_subscribers", map[string]any{"campaignId": 12}, http.MethodGet, "/lists/12/subscribers", "subscribers"},
		{"referralhero.get_subscriber", map[string]any{"campaignId": 12, "subscriberId": 3}, http.MethodGet, "/lists/12/subscribers/3", "data"},
		{"referralhero.update_subscriber", map[string]any{"campaignId": 12, "subscriberId": 3, "points": 10}, http.MethodPost, "/lists/12/subscribers/3", "data"},
		{"referralhero.delete_subscriber", map[string]any{"campaignId": 12, "subscriberId": 3}, http.MethodDelete, "/lists/12/subscribers/3", "data"},
		{"referralhero.track_conversion", map[string]any{"campaignId": 12, "email": "a@b.com"}, http.MethodPost, "/lists/12/subscribers/track_referral_conversion_event", "data"},
		{"referralhero.confirm_referral", map[string]any{"campaignId": 12, "subscriberId": 3}, http.MethodPost, "/lists/12/subscribers/3/confirm", "data"},
	}

	for _, tc := range cases {
		executor := newReferralheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("Authorization") != "Bearer referralhero-secret" {
				t.Errorf("%s: missing auth", tc.action)
			}
			if tc.action == "referralhero.add_subscriber" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["email"] != "a@b.com" {
					t.Errorf("add_subscriber body = %#v", body)
				}
			}
			w.Header().Set("content-type", "application/json")
			switch tc.key {
			case "lists":
				_, _ = w.Write([]byte(`{"data":{"lists":[],"pagination":{}},"calls_left":9}`))
			case "ranking":
				_, _ = w.Write([]byte(`{"data":{"ranking":[]}}`))
			case "rewards":
				_, _ = w.Write([]byte(`{"data":[]}`))
			case "subscribers":
				_, _ = w.Write([]byte(`{"data":{"subscribers":[],"pagination":{}}}`))
			default:
				_, _ = w.Write([]byte(`{"data":{"id":1}}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: referralheroTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestReferralheroValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newReferralheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"invalid_token","message":"invalid referralhero-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "referralhero.list_lists", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "referralhero.unknown", Credentials: referralheroTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "referralhero.list_lists", Credentials: referralheroTestCredentials})
	if err == nil || strings.Contains(err.Error(), "referralhero-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}

	limited := newReferralheroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"error","code":"too_many_calls","message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "referralhero.list_lists", Credentials: referralheroTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
