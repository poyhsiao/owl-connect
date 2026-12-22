package marketing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func mailboxlayerTestExecutor(t *testing.T, handler http.HandlerFunc) *mailboxlayerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailboxlayerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func mailboxlayerExecute(executor *mailboxlayerExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mailboxlayer.check_email",
		Input:       input,
		Credentials: credentials,
	})
}

func TestMailboxlayerExecutorQueries(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := mailboxlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/check" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"email":"user@example.com","format_valid":true,"score":0.8}`)
	})

	out, err := mailboxlayerExecute(executor, map[string]any{
		"email": "user@example.com",
		"smtp":  true,
		"mx":    false,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("access_key") != "secret" || lastQuery.Get("email") != "user@example.com" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("smtp") != "1" || lastQuery.Get("mx") != "0" {
		t.Fatalf("flags = %v", lastQuery)
	}
	if lastQuery.Has("free") {
		t.Fatalf("free flag sent when absent: %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["format_valid"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestMailboxlayerExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := mailboxlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"email": ""}, {"email": 42}} {
		_, err := mailboxlayerExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailboxlayer.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestMailboxlayerExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"invalid key", http.StatusOK, `{"success":false,"error":{"code":101,"info":"invalid key"}}`, "invalid_input"},
		{"no email", http.StatusOK, `{"success":false,"error":{"code":210,"info":"email missing"}}`, "invalid_input"},
		{"quota", http.StatusOK, `{"success":false,"error":{"code":104,"info":"quota"}}`, "rate_limited"},
		{"other error", http.StatusOK, `{"success":false,"error":{"code":999,"info":"boom"}}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{}`, "provider_error"},
		{"non-json", http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := mailboxlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := mailboxlayerExecute(executor, map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestMailboxlayerExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := mailboxlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := mailboxlayerExecute(executor, map[string]any{"email": "user@example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
