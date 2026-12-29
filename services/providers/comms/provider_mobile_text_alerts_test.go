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

const mobileTextAlertsTestCredentials = `{"apiKey":"mta-secret"}`

func newMobileTextAlertsTestExecutor(t *testing.T, handler http.HandlerFunc) *mobileTextAlertsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMobileTextAlertsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMobileTextAlertsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantBody             map[string]any
	}{
		{"mobile_text_alerts.list_subscribers", http.MethodGet, "/subscribers", map[string]any{"page": 1}, nil},
		{"mobile_text_alerts.get_subscriber", http.MethodGet, "/subscribers/sub-1", map[string]any{"subscriberId": "sub-1"}, nil},
		{"mobile_text_alerts.create_subscriber", http.MethodPost, "/subscribers", map[string]any{"firstName": "Ada", "e164Number": "+886912345678"}, map[string]any{"firstName": "Ada", "e164Number": "+886912345678"}},
		{"mobile_text_alerts.update_subscriber", http.MethodPatch, "/subscribers/sub-1", map[string]any{"subscriberId": "sub-1", "email": "ada@example.com"}, map[string]any{"email": "ada@example.com"}},
		{"mobile_text_alerts.delete_subscriber", http.MethodDelete, "/subscribers/sub-1", map[string]any{"subscriberId": "sub-1"}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotBody map[string]any
			executor := newMobileTextAlertsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				if gotMethod == http.MethodDelete {
					_, _ = io.WriteString(w, `{"message":"deleted"}`)
					return
				}
				_, _ = io.WriteString(w, `{"message":"ok","data":{"id":"sub-1"},"rows":[],"page":1,"pageSize":20,"total":0}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mobileTextAlertsTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer mta-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantBody {
				if gotBody[key] != value {
					t.Errorf("body[%q] = %#v, want %#v", key, gotBody[key], value)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestMobileTextAlertsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMobileTextAlertsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"bad mta-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mobile_text_alerts.get_subscriber", Credentials: mobileTextAlertsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mobile_text_alerts.get_subscriber", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mobile_text_alerts.unknown", Credentials: mobileTextAlertsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mobile_text_alerts.list_subscribers", Credentials: mobileTextAlertsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mta-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
