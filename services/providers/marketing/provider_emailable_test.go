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

func newEmailableTestExecutor(t *testing.T, handler http.HandlerFunc) *emailableExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEmailableExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEmailableActions(t *testing.T) {
	t.Parallel()

	var authorization, batchBody string
	executor := newEmailableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		switch r.URL.Path {
		case "/v1/account":
			_, _ = io.WriteString(w, `{"owner_email":"a@example.com","available_credits":100}`)
		case "/v1/verify":
			_, _ = io.WriteString(w, `{"email":"a@example.com","state":"deliverable","reason":"valid","score":95}`)
		case "/v1/batch":
			if r.Method == http.MethodPost {
				raw, _ := io.ReadAll(r.Body)
				batchBody = string(raw)
				_, _ = io.WriteString(w, `{"id":"b1","message":"queued"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"b1","message":"done","processed":2,"total":2,"emails":[{"email":"a@example.com","state":"deliverable","reason":"valid"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"emailable.get_account_info", nil},
		{"emailable.verify_email", map[string]any{"email": "a@example.com"}},
		{"emailable.verify_batch_emails", map[string]any{"emails": []any{"a@example.com", "b@example.com"}}},
		{"emailable.get_batch_status", map[string]any{"batch_id": "b1"}},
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
	if authorization != "Bearer s3cr3t-key" || !strings.Contains(batchBody, "a@example.com,b@example.com") {
		t.Fatalf("authorization=%q batchBody=%q", authorization, batchBody)
	}
}

func TestEmailableValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEmailableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"s3cr3t-key rejected"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"emailable.verify_email", nil},
		{"emailable.verify_batch_emails", map[string]any{"emails": []any{}}},
		{"emailable.get_batch_status", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "emailable.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "emailable.get_account_info", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "emailable.get_account_info", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEmailableProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEmailableProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/v1/account",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
