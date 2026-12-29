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

const onesignalTestCredentials = `{"apiKey":"onesignal-secret","appId":"app-1"}`

func newOneSignalTestExecutor(t *testing.T, handler http.HandlerFunc) *oneSignalExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOneSignalExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOneSignalActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
	}{
		{"onesignal_rest_api.create_push_notification", map[string]any{"contents": map[string]any{"en": "Hello"}, "included_segments": []any{"All"}}, http.MethodPost, "/notifications", "c=push", map[string]any{"app_id": "app-1", "contents": map[string]any{"en": "Hello"}, "included_segments": []any{"All"}}},
		{"onesignal_rest_api.list_messages", map[string]any{"limit": 5, "kind": 0}, http.MethodGet, "/notifications", "app_id=app-1&kind=0&limit=5", nil},
		{"onesignal_rest_api.get_message", map[string]any{"message_id": "m1"}, http.MethodGet, "/notifications/m1", "app_id=app-1", nil},
		{"onesignal_rest_api.cancel_message", map[string]any{"message_id": "m1"}, http.MethodDelete, "/notifications/m1", "app_id=app-1", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOneSignalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != "Key onesignal-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"m1","recipients":3}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: onesignalTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOneSignalValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOneSignalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":["onesignal-secret rejected"]}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"onesignal_rest_api.create_push_notification", nil},
		{"onesignal_rest_api.create_push_notification", map[string]any{"contents": map[string]any{"en": "Hi"}}},
		{"onesignal_rest_api.create_push_notification", map[string]any{"contents": map[string]any{"en": "Hi"}, "included_segments": []any{"All"}, "include_aliases": map[string]any{"external_id": []any{"u1"}}}},
		{"onesignal_rest_api.create_push_notification", map[string]any{"contents": map[string]any{"en": "Hi"}, "included_segments": []any{"All"}, "app_id": "override"}},
		{"onesignal_rest_api.get_message", nil},
		{"onesignal_rest_api.cancel_message", nil},
		{"onesignal_rest_api.list_messages", map[string]any{"limit": 0}},
		{"onesignal_rest_api.list_messages", map[string]any{"limit": 51}},
		{"onesignal_rest_api.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: onesignalTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "onesignal_rest_api.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onesignal_rest_api.list_messages",
		Credentials: `{"apiKey":"onesignal-secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onesignal_rest_api.list_messages",
		Credentials: onesignalTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "onesignal-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
