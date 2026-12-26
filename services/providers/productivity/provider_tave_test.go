package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const taveTestCredentials = `{"apiKey":"tave-secret"}`

func newTaveTestExecutor(t *testing.T, handler http.HandlerFunc) *taveExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTaveExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTaveActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
	}{
		{action: "tave.list_contacts", input: map[string]any{"page": 1}, wantPath: "/address-book?page=1", response: `{"items":[{"id":1}],"meta":{"total":1}}`},
		{action: "tave.get_contact", input: map[string]any{"id": "1"}, wantPath: "/address-book/1", response: `{"id":1}`},
		{action: "tave.get_my_studio", wantPath: "/studio/me", response: `{"id":"s1","name":"Studio"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTaveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.wantPath)
				}
				if got := r.Header.Get("X-Api-Key"); got != "tave-secret" {
					t.Errorf("X-Api-Key = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: taveTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTaveValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTaveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tave-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tave.get_my_studio", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tave.get_contact", Credentials: taveTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tave.get_my_studio", Credentials: taveTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tave-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tave.unknown", Credentials: taveTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
