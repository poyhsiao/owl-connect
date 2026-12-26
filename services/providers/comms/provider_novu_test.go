package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const novuTestCredentials = `{"apiKey":"novu-secret"}`

func newNovuTestExecutor(t *testing.T, handler http.HandlerFunc) *novuExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNovuExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNovuActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
		output string
	}{
		{"novu.search_subscribers", map[string]any{"email": "a@b.com", "limit": 10}, http.MethodGet, "/v2/subscribers", "email=a%40b.com&limit=10", nil, `{"data":[],"next":null,"previous":null,"totalCount":0,"totalCountCapped":false}`},
		{"novu.create_subscriber", map[string]any{"subscriberId": "u1", "email": "a@b.com", "failIfExists": true, "idempotencyKey": "k1"}, http.MethodPost, "/v2/subscribers", "failIfExists=true", map[string]any{"subscriberId": "u1", "email": "a@b.com"}, `{"subscriberId":"u1"}`},
		{"novu.get_subscriber", map[string]any{"subscriberId": "u1"}, http.MethodGet, "/v2/subscribers/u1", "", nil, `{"subscriberId":"u1"}`},
		{"novu.update_subscriber", map[string]any{"subscriberId": "u1", "firstName": "Ada"}, http.MethodPatch, "/v2/subscribers/u1", "", map[string]any{"firstName": "Ada"}, `{"subscriberId":"u1","firstName":"Ada"}`},
		{"novu.trigger_event", map[string]any{"name": "welcome", "to": map[string]any{"subscriberId": "u1"}, "payload": map[string]any{"msg": "hi"}}, http.MethodPost, "/v1/events/trigger", "", map[string]any{"name": "welcome", "to": map[string]any{"subscriberId": "u1"}, "payload": map[string]any{"msg": "hi"}}, `{"acknowledged":true,"status":"processed","transactionId":"tx1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNovuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "ApiKey novu-secret" {
					t.Errorf("missing ApiKey auth")
				}
				if tc.action == "novu.create_subscriber" && r.Header.Get("idempotency-key") != "k1" {
					t.Errorf("missing idempotency-key")
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					wantJSON, _ := json.Marshal(tc.body)
					gotJSON, _ := json.Marshal(got)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: novuTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNovuValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNovuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"novu-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"novu.create_subscriber", map[string]any{}},
		{"novu.get_subscriber", map[string]any{}},
		{"novu.update_subscriber", map[string]any{}},
		{"novu.trigger_event", map[string]any{"name": "welcome"}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: novuTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "novu.search_subscribers", Credentials: `{"apiKey":"novu-secret","apiBaseUrl":"https://evil.example.com"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "novu.search_subscribers", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "novu.search_subscribers", Credentials: novuTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "novu-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "novu.unknown", Credentials: novuTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNovuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "novu.search_subscribers", Credentials: novuTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
