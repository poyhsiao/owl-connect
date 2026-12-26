package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const onePasswordEventsTestCredentials = `{"apiKey":"events-secret","baseUrl":"https://93.184.216.34"}`

func newOnePasswordEventsTestExecutor(t *testing.T, handler http.HandlerFunc) *onePasswordEventsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOnePasswordEventsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOnePasswordEventsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		body   map[string]any
	}{
		{"one_password_events.list_audit_events", map[string]any{"startTime": "2026-01-01", "limit": 5}, "/api/v2/auditevents", map[string]any{"start_time": "2026-01-01", "limit": float64(5)}},
		{"one_password_events.list_item_usages", map[string]any{"cursor": "cur1"}, "/api/v2/itemusages", map[string]any{"cursor": "cur1"}},
		{"one_password_events.list_sign_in_attempts", nil, "/api/v2/signinattempts", map[string]any{}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOnePasswordEventsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("got %s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				if r.Header.Get("authorization") != "Bearer events-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				var got map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Fatalf("decode body: %v", err)
				}
				want, _ := json.Marshal(tc.body)
				have, _ := json.Marshal(got)
				if string(have) != string(want) {
					t.Errorf("body = %s, want %s", have, want)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"cursor":"cur2","has_more":true,"items":[{"uuid":"e1"}]}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: onePasswordEventsTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			body := result.(map[string]any)
			if body["cursor"] != "cur2" || body["hasMore"] != true {
				t.Fatalf("result = %#v", body)
			}
		})
	}
}

func TestOnePasswordEventsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOnePasswordEventsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"events-secret denied"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"one_password_events.list_audit_events", map[string]any{"cursor": "cur1", "startTime": "2026-01-01"}},
		{"one_password_events.list_audit_events", map[string]any{"limit": 0}},
		{"one_password_events.list_audit_events", map[string]any{"limit": 1001}},
		{"one_password_events.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: onePasswordEventsTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "one_password_events.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "one_password_events.list_audit_events",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	direct := NewOnePasswordEventsExecutor()
	direct.client = executor.client
	_, err = direct.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "one_password_events.list_audit_events",
		Credentials: `{"apiKey":"events-secret","baseUrl":"http://127.0.0.1"}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "one_password_events.list_audit_events",
		Credentials: onePasswordEventsTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "events-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
