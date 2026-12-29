package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const expofpTestCredentials = `{"apiKey":"secret-expofp-token"}`

func newExpofpTestExecutor(t *testing.T, handler http.HandlerFunc) *expofpExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewExpofpExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestExpofpActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		body   map[string]any
		resp   string
	}{
		{"expofp.list_expos", nil, "/list-events", nil, `[{"id":1,"key":"e1","name":"Expo"}]`},
		{"expofp.list_exhibitors", map[string]any{"eventId": float64(1)}, "/list-exhibitors", map[string]any{"eventId": float64(1)}, `[{"id":10}]`},
		{"expofp.get_exhibitor", map[string]any{"id": float64(10)}, "/get-exhibitor", map[string]any{"id": float64(10)}, `{"id":10}`},
		{"expofp.get_exhibitor_id", map[string]any{"eventId": float64(1), "externalId": "ext1"}, "/get-exhibitor-id", map[string]any{"eventId": float64(1), "externalId": "ext1"}, `{"id":10}`},
		{"expofp.add_exhibitor", map[string]any{"eventId": float64(1), "name": "Acme"}, "/add-exhibitor", map[string]any{"eventId": float64(1), "name": "Acme"}, `{"id":10}`},
		{"expofp.update_exhibitor", map[string]any{"id": float64(10), "name": "Acme2"}, "/update-exhibitor", map[string]any{"id": float64(10), "name": "Acme2"}, `{}`},
		{"expofp.delete_exhibitor", map[string]any{"id": float64(10)}, "/delete-exhibitor", map[string]any{"id": float64(10)}, `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath string
			var gotBody map[string]any
			executor := newExpofpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.resp)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: expofpTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodPost || gotPath != tc.path {
				t.Errorf("request = %s %s, want POST %s", gotMethod, gotPath, tc.path)
			}
			if gotBody["token"] != "secret-expofp-token" {
				t.Errorf("body token = %#v", gotBody["token"])
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestExpofpValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newExpofpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "expofp.get_exhibitor", Input: map[string]any{}, Credentials: expofpTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "expofp.get_exhibitor_id", Input: map[string]any{"eventId": float64(1)}, Credentials: expofpTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "expofp.list_expos", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "expofp.unknown", Credentials: expofpTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newExpofpTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-expofp-token"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "expofp.list_expos", Credentials: expofpTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-expofp-token") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
