package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newEnormailTestExecutor(t *testing.T, handler http.HandlerFunc) *enormailExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEnormailExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEnormailActions(t *testing.T) {
	t.Parallel()

	var calls []string
	var authorization string
	executor := newEnormailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		calls = append(calls, r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/senders.json"):
			_, _ = io.WriteString(w, `[{"id":1}]`)
		case r.URL.Path == "/lists.json":
			_, _ = io.WriteString(w, `[{"id":2}]`)
		default:
			_, _ = io.WriteString(w, `{"id":1}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"enormail.get_account", nil},
		{"enormail.list_senders", nil},
		{"enormail.list_lists", map[string]any{"page": 1}},
		{"enormail.get_list", map[string]any{"listid": "2"}},
		{"enormail.list_contacts", map[string]any{"listid": "2", "state": "active", "page": 1}},
		{"enormail.get_contact", map[string]any{"listid": "2", "email": "a@example.com"}},
		{"enormail.list_mailings", map[string]any{"state": "sent"}},
		{"enormail.get_mailing_stats", map[string]any{"mailingid": "3"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if len(calls) != 8 || authorization != "Basic czNjcjN0LWtleTo=" {
		t.Fatalf("calls=%v auth=%q", calls, authorization)
	}
}

func TestEnormailValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEnormailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"s3cr3t-key rejected"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"enormail.get_list", nil},
		{"enormail.get_list", map[string]any{"listid": ".."}},
		{"enormail.unknown", nil},
	} {
		expect := "invalid_input"
		if tc.action == "enormail.unknown" {
			expect = "action_not_found"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, expect)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "enormail.get_account", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "enormail.get_account", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") || strings.Contains(err.Error(), "czNjcjN0LWtleTo=") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEnormailProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key","auth":"czNjcjN0LWtleTo="}`)
	})
	proxy := NewEnormailProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/account.json",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") || strings.Contains(string(response.Body), "czNjcjN0LWtleTo=") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
