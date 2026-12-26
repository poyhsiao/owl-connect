package marketing

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func clearoutTestExecutor(t *testing.T, handler http.HandlerFunc) *clearoutExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewClearoutExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func clearoutExecute(executor *clearoutExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestClearoutExecutorGetCredits(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	executor := clearoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization = r.Method, r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"status":"success","data":{"available_credits":42}}`)
	})

	out, err := clearoutExecute(executor, "clearout.get_available_credits", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodGet || path != "/email_verify/getcredits" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %s %q", method, path, authorization)
	}
	data := out.(map[string]any)["data"].(map[string]any)
	if data["available_credits"] != float64(42) {
		t.Fatalf("output = %#v", out)
	}
}

func TestClearoutExecutorInstantVerify(t *testing.T) {
	t.Parallel()
	var body []byte
	var contentType string
	executor := clearoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/email_verify/instant" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		contentType = r.Header.Get("Content-Type")
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"status":"success","data":{"email_address":"a@b.co","status":"valid"}}`)
	})

	out, err := clearoutExecute(executor, "clearout.instant_verify_email", map[string]any{
		"email":   "a@b.co",
		"timeout": float64(5000),
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if contentType != "application/json" {
		t.Fatalf("content type = %q", contentType)
	}
	if string(body) != `{"email":"a@b.co","timeout":5000}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["data"].(map[string]any)["status"] != "valid" {
		t.Fatalf("output = %#v", out)
	}
}

func TestClearoutExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := clearoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"email": ""}, {"email": "a@b.co", "timeout": "soon"}} {
		_, err := clearoutExecute(executor, "clearout.verify_disposable_email", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := clearoutExecute(executor, "clearout.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestClearoutExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid email"}`, "invalid_input"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad token"}`, "provider_error"},
		{"payment required", http.StatusPaymentRequired, `{"error":{"message":"no credits"}}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{}`, "provider_error"},
		{"invalid json", http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := clearoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := clearoutExecute(executor, "clearout.verify_role_account_email", map[string]any{"email": "a@b.co"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestClearoutExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := clearoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`, `{"apiKey":"secret","baseUrl":"http://evil.example"}`} {
		_, err := clearoutExecute(executor, "clearout.get_available_credits", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestClearoutProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	_, err := NewClearoutProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/email_verify/getcredits", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
