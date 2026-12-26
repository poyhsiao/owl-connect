package comms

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

const mumbleTestCredentials = `{"apiKey":"mumble-secret"}`

func newMumbleTestExecutor(t *testing.T, handler http.HandlerFunc) *mumbleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMumbleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMumbleActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotKey string
	var gotBody map[string]any
	executor := newMumbleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("mumble-api-key")
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		switch gotPath {
		case "/get-customer":
			_, _ = io.WriteString(w, `{"customer":{"customer_phone":"555"}}`)
		case "/get-all-customers":
			_, _ = io.WriteString(w, `{"customers":[{"customer_phone":"555"}],"total":1}`)
		case "/get-labels":
			_, _ = io.WriteString(w, `{"labels":["vip"]}`)
		default:
			_, _ = io.WriteString(w, `{"success":true,"message":"ok"}`)
		}
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"mumble.create_customer", http.MethodPost, "/add-new-customer", map[string]any{"customerPhone": "555", "name": "Ann"}},
		{"mumble.update_customer", http.MethodPost, "/edit-customer", map[string]any{"customerPhone": "555", "customFields": map[string]any{"a": "b"}}},
		{"mumble.get_customer", http.MethodGet, "/get-customer", map[string]any{"customerPhone": "555"}},
		{"mumble.list_customers", http.MethodGet, "/get-all-customers", map[string]any{"page": float64(1)}},
		{"mumble.delete_customer", http.MethodDelete, "/delete-customer", map[string]any{"customerPhone": "555"}},
		{"mumble.create_label", http.MethodPost, "/add-new-label", map[string]any{"labelName": "vip"}},
		{"mumble.list_labels", http.MethodGet, "/get-labels", map[string]any{}},
		{"mumble.delete_label", http.MethodDelete, "/delete-label", map[string]any{"labelName": "vip"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mumbleTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "mumble-secret" || out == nil {
				t.Errorf("got %s %s key=%q out=%#v", gotMethod, gotPath, gotKey, out)
			}
		})
	}
}

func TestMumbleErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMumbleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad mumble-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mumble.get_customer", Input: map[string]any{}, Credentials: mumbleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mumble.list_labels", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mumble.unknown", Credentials: mumbleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mumble.list_labels", Credentials: mumbleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mumble-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
