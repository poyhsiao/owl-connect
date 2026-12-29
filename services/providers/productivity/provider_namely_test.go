package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const namelyTestCredentials = `{"apiKey":"namely-secret","company":"acme"}`

func newNamelyTestExecutor(t *testing.T, handler http.HandlerFunc) *namelyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNamelyExecutor()
	executor.client = server.Client()
	executor.baseURLForCompany = func(_ string) string { return server.URL }

	return executor
}

func TestNamelyActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery, gotAuth string
	executor := newNamelyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotAuth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		switch gotPath {
		case "/profiles", "/profile_fields":
			key := "profiles"
			if gotPath == "/profile_fields" {
				key = "profile_fields"
			}
			_, _ = io.WriteString(w, `{"`+key+`":[{"id":"1"}],"meta":{"total":1},"links":{}}`)
		case "/profiles/me":
			_, _ = io.WriteString(w, `{"profiles":[{"id":"me","first_name":"Ada"}]}`)
		default:
			_, _ = io.WriteString(w, `{"profile":{"id":"1","first_name":"Ada"}}`)
		}
	})

	cases := []struct {
		action, method, path, query string
		input                       map[string]any
	}{
		{"namely.list_profiles", http.MethodGet, "/profiles", "page=1&per_page=5", map[string]any{"page": float64(1), "perPage": float64(5)}},
		{"namely.get_profile", http.MethodGet, "/profiles/p1", "", map[string]any{"profileId": "p1"}},
		{"namely.get_current_profile", http.MethodGet, "/profiles/me", "", map[string]any{}},
		{"namely.list_profile_fields", http.MethodGet, "/profile_fields", "", map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: namelyTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotQuery != tc.query || gotAuth != "Bearer namely-secret" || out == nil {
				t.Errorf("got %s %s?%s auth=%q out=%#v", gotMethod, gotPath, gotQuery, gotAuth, out)
			}
		})
	}
}

func TestNamelyErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newNamelyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"errors":[{"message":"bad namely-secret"}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "namely.get_profile", Input: map[string]any{}, Credentials: namelyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "namely.list_profiles", Credentials: `{"apiKey":"k","company":"https://evil.com"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "namely.list_profiles", Credentials: `bad-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "namely.unknown", Credentials: namelyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "namely.list_profiles", Credentials: namelyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "namely-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
