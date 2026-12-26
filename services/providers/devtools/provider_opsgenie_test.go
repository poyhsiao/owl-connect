package devtools

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const opsgenieCredentials = `{"apiKey":"og-secret","environment":"us"}`

func newOpsgenieTestExecutor(t *testing.T, handler http.HandlerFunc) *opsgenieExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpsgenieExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpsgenieActions(t *testing.T) {
	t.Parallel()

	var createBody map[string]any
	var mutateBody map[string]any
	executor := newOpsgenieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "GenieKey og-secret" {
			t.Errorf("missing GenieKey auth")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/account":
			_, _ = io.WriteString(w, `{"data":{"name":"Acme","plan":"Enterprise"},"requestId":"r1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/alerts":
			if r.URL.Query().Get("limit") != "5" || r.URL.Query().Get("order") != "desc" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"a1"}],"paging":{"offset":0,"limit":5,"count":1},"requestId":"r2"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/alerts/a1":
			_, _ = io.WriteString(w, `{"data":{"id":"a1"},"requestId":"r3"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v2/alerts":
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			_, _ = io.WriteString(w, `{"result":"Request will be processed","requestId":"r4"}`)
		case r.Method == http.MethodPost && (r.URL.Path == "/v2/alerts/a1/acknowledge" || r.URL.Path == "/v2/alerts/a1/close"):
			_ = json.NewDecoder(r.Body).Decode(&mutateBody)
			_, _ = io.WriteString(w, `{"result":"Request will be processed","requestId":"r5"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/alerts/requests/r5":
			_, _ = io.WriteString(w, `{"data":{"status":"success"},"requestId":"r6"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.get_current_account", Credentials: opsgenieCredentials,
	})
	if err != nil || out.(map[string]any)["account"].(map[string]any)["name"] != "Acme" {
		t.Fatalf("get_current_account: %v, %v", err, out)
	}
	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.list_alerts", Credentials: opsgenieCredentials,
		Input: map[string]any{"limit": 5, "order": "desc"},
	})
	if err != nil || out.(map[string]any)["requestId"] != "r2" {
		t.Fatalf("list_alerts: %v, %v", err, out)
	}
	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.get_alert", Credentials: opsgenieCredentials,
		Input: map[string]any{"identifier": "a1", "identifierType": "id"},
	})
	if err != nil || out.(map[string]any)["alert"].(map[string]any)["id"] != "a1" {
		t.Fatalf("get_alert: %v, %v", err, out)
	}
	for _, action := range []string{"opsgenie.create_alert", "opsgenie.acknowledge_alert", "opsgenie.close_alert"} {
		input := map[string]any{"message": "disk full", "priority": "P1"}
		if action != "opsgenie.create_alert" {
			input = map[string]any{"identifier": "a1", "note": "handled"}
		}
		out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: action, Credentials: opsgenieCredentials, Input: input,
		})
		if err != nil || out.(map[string]any)["requestId"] != "r4" && out.(map[string]any)["requestId"] != "r5" {
			t.Fatalf("%s: %v, %v", action, err, out)
		}
	}
	if createBody["message"] != "disk full" || mutateBody["note"] != "handled" {
		t.Fatalf("bodies: create=%v mutate=%v", createBody, mutateBody)
	}
	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.get_request_status", Credentials: opsgenieCredentials,
		Input: map[string]any{"requestId": "r5"},
	})
	if err != nil || out.(map[string]any)["data"].(map[string]any)["status"] != "success" {
		t.Fatalf("get_request_status: %v, %v", err, out)
	}
}

func TestOpsgenieValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpsgenieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"og-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"opsgenie.get_alert", map[string]any{}},
		{"opsgenie.create_alert", map[string]any{}},
		{"opsgenie.acknowledge_alert", map[string]any{}},
		{"opsgenie.close_alert", map[string]any{}},
		{"opsgenie.get_request_status", map[string]any{}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: opsgenieCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "opsgenie.get_current_account", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.get_current_account", Credentials: `{"apiKey":"og-secret","environment":"ap"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.get_current_account", Credentials: opsgenieCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "og-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.unknown", Credentials: opsgenieCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpsgenieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opsgenie.get_current_account", Credentials: opsgenieCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
