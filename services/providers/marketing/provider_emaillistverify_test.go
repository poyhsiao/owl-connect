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

func newEmailListVerifyTestExecutor(t *testing.T, handler http.HandlerFunc) *emaillistverifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEmailListVerifyExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEmailListVerifyActions(t *testing.T) {
	t.Parallel()

	var secret string
	var uploadBody string
	executor := newEmailListVerifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		secret = r.URL.Query().Get("secret")
		switch r.URL.Path {
		case "/api/verifyEmail":
			_, _ = io.WriteString(w, "deliverable")
		case "/api/verifyEmailDetailed":
			_, _ = io.WriteString(w, `{"result":"deliverable","reason":"valid"}`)
		case "/api/credits":
			_, _ = io.WriteString(w, `{"credits":150}`)
		case "/api/verifyApiFile":
			raw, _ := io.ReadAll(r.Body)
			uploadBody = string(raw)
			_, _ = io.WriteString(w, "list-42")
		case "/api/checkDisposable":
			_, _ = io.WriteString(w, `{"disposable":false}`)
		case "/api/maillists/list-42/progress":
			_, _ = io.WriteString(w, `{"progress":100}`)
		case "/api/maillists/list-42":
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "text/csv")
			w.Header().Set("Content-Disposition", `attachment; filename="list-42.csv"`)
			_, _ = io.WriteString(w, "email,status\na@example.com,valid\n")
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
		{"emaillistverify.verify_email", map[string]any{"email": "a@example.com"}},
		{"emaillistverify.verify_email_detailed", map[string]any{"email": "a@example.com"}},
		{"emaillistverify.get_credits", nil},
		{"emaillistverify.upload_email_list", map[string]any{"fileName": "list.csv", "contentText": "a@example.com", "quality": "high"}},
		{"emaillistverify.check_disposable", map[string]any{"domain": "example.com"}},
		{"emaillistverify.get_email_list_progress", map[string]any{"emailListId": "list-42"}},
		{"emaillistverify.download_email_list", map[string]any{"emailListId": "list-42", "format": "csv"}},
		{"emaillistverify.delete_email_list", map[string]any{"emailListId": "list-42"}},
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
	if secret != "s3cr3t-key" || !strings.Contains(uploadBody, "a@example.com") {
		t.Fatalf("secret=%q uploadBody=%q", secret, uploadBody)
	}
}

func TestEmailListVerifyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEmailListVerifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/verifyEmail" {
			_, _ = io.WriteString(w, "error_credit")
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"s3cr3t-key rejected"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"emaillistverify.verify_email", nil},
		{"emaillistverify.upload_email_list", map[string]any{"fileName": "a.csv"}},
		{"emaillistverify.upload_email_list", map[string]any{"fileName": "a.csv", "contentText": "a", "contentBase64": "YQ=="}},
		{"emaillistverify.delete_email_list", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "emaillistverify.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "emaillistverify.get_credits", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "emaillistverify.verify_email", Credentials: credentials, Input: map[string]any{"email": "a@example.com"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "emaillistverify.get_credits", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEmailListVerifyProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"secret":"s3cr3t-key"}`)
	})
	proxy := NewEmailListVerifyProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/api/credits",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
