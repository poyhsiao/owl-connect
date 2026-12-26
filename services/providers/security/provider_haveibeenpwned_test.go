package security

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const haveibeenpwnedTestCredentials = `{"apiKey":"hibp_secret"}`

func newHaveibeenpwnedTestExecutor(t *testing.T, handler http.HandlerFunc) *haveibeenpwnedExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHaveibeenpwnedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHaveibeenpwnedActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newHaveibeenpwnedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("hibp-api-key") != "hibp_secret" {
			t.Errorf("hibp-api-key = %q", r.Header.Get("hibp-api-key"))
		}
		if r.URL.Path == "/breachedAccount/none@example.com" || r.URL.Path == "/pasteAccount/none@example.com" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == "/dataClasses" {
			_, _ = io.WriteString(w, `["Email addresses","Passwords"]`)
			return
		}
		if r.URL.Path == "/breaches" {
			_, _ = io.WriteString(w, `[{"Name":"Adobe"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"Name":"Adobe","Title":"Adobe"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "haveibeenpwned.list_breaches", Credentials: haveibeenpwnedTestCredentials,
		Input: map[string]any{"domain": "adobe.com"},
	})
	if err != nil || len(out.(map[string]any)["breaches"].([]any)) != 1 {
		t.Fatalf("list_breaches = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "haveibeenpwned.get_breach", Credentials: haveibeenpwnedTestCredentials,
		Input: map[string]any{"name": "Adobe"},
	})
	if err != nil || out.(map[string]any)["breach"].(map[string]any)["Name"] != "Adobe" {
		t.Fatalf("get_breach = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "haveibeenpwned.search_breached_account", Credentials: haveibeenpwnedTestCredentials,
		Input: map[string]any{"emailAddress": "none@example.com"},
	})
	if err != nil || len(out.(map[string]any)["breaches"].([]any)) != 0 {
		t.Fatalf("search_breached_account 404 = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "haveibeenpwned.list_pastes_for_account", Credentials: haveibeenpwnedTestCredentials,
		Input: map[string]any{"emailAddress": "none@example.com"},
	})
	if err != nil || len(out.(map[string]any)["pastes"].([]any)) != 0 {
		t.Fatalf("list_pastes_for_account 404 = %#v, %v", out, err)
	}
	if len(seen) != 4 || !strings.Contains(seen[0], "Domain=adobe.com") ||
		seen[1] != "GET /breach/Adobe" ||
		!strings.Contains(seen[2], "truncateResponse=false") {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHaveibeenpwnedErrors(t *testing.T) {
	t.Parallel()

	executor := newHaveibeenpwnedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad hibp_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "haveibeenpwned.get_breach", Credentials: haveibeenpwnedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "haveibeenpwned.get_latest_breach", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "haveibeenpwned.get_latest_breach", Credentials: haveibeenpwnedTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hibp_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "haveibeenpwned.unknown", Credentials: haveibeenpwnedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
