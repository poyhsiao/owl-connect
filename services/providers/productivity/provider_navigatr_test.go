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

const navigatrTestCredentials = `{"apiKey":"navigatr-secret"}`

func newNavigatrTestExecutor(t *testing.T, handler http.HandlerFunc) *navigatrExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNavigatrExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestNavigatrActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery, gotKey string
	var gotBody map[string]any
	executor := newNavigatrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotKey = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Access-Token")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		if strings.Contains(gotPath, "/assertions") || gotPath == "/badge/" {
			_, _ = io.WriteString(w, `[{"id":1}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":1,"status":"ok"}`)
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"navigatr.list_badges", http.MethodGet, "/badge/", map[string]any{"keyword": "test"}},
		{"navigatr.get_badge", http.MethodGet, "/badge/b1", map[string]any{"badge_id": "b1"}},
		{"navigatr.issue_badge", http.MethodPut, "/badge/b1/issue", map[string]any{"badge_id": "b1", "provider_id": "p1", "recipient_email": "a@b.com"}},
		{"navigatr.list_badge_assertions", http.MethodGet, "/badge/b1/assertions", map[string]any{"badge_id": "b1"}},
		{"navigatr.get_badge_assertion", http.MethodGet, "/badge_assertion/a1", map[string]any{"badge_assertion_id": "a1"}},
		{"navigatr.verify_badge_assertion", http.MethodGet, "/badge_assertion/a1/verify", map[string]any{"badge_assertion_id": "a1"}},
		{"navigatr.revoke_badge_assertion", http.MethodPut, "/badge_assertion/a1/revoke", map[string]any{"badge_assertion_id": "a1", "revocation_reason": "expired"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: navigatrTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "navigatr-secret" || out == nil {
				t.Errorf("got %s %s?%s key=%q out=%#v", gotMethod, gotPath, gotQuery, gotKey, out)
			}
		})
	}
}

func TestNavigatrErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newNavigatrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"invalid navigatr-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "navigatr.get_badge", Credentials: navigatrTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "navigatr.list_badges", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "navigatr.unknown", Credentials: navigatrTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "navigatr.list_badges", Credentials: navigatrTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "navigatr-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
