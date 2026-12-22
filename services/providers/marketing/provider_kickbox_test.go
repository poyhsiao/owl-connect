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

func kickboxTestExecutor(t *testing.T, handler http.HandlerFunc) *kickboxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewKickboxExecutor()
	executor.client = server.Client()
	executor.baseURL, executor.openAPIURL = server.URL, server.URL

	return executor
}

func kickboxExecute(executor *kickboxExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestKickboxExecutorVerifyEmail(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := kickboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/verify" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"result":"deliverable","reason":"accepted_email","sendex":0.9}`)
	})

	out, err := kickboxExecute(executor, "kickbox.verify_email", map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("apikey") != "secret" || lastQuery.Get("email") != "user@example.com" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["result"] != "deliverable" {
		t.Fatalf("output = %#v", out)
	}
}

func TestKickboxExecutorCheckDisposableEmail(t *testing.T) {
	t.Parallel()
	executor := kickboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/disposable/example.com" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Has("apikey") {
			t.Errorf("unexpected apikey: %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"disposable":true}`)
	})

	out, err := kickboxExecute(executor, "kickbox.check_disposable_email", map[string]any{"domain_or_email": "example.com"}, "")
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok || result["disposable"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestKickboxExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := kickboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"email": ""}, {"email": 42}} {
		_, err := kickboxExecute(executor, "kickbox.verify_email", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, input := range []map[string]any{{}, {"domain_or_email": ""}, {"domain_or_email": 42}} {
		_, err := kickboxExecute(executor, "kickbox.check_disposable_email", input, "")
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kickbox.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestKickboxExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"forbidden", http.StatusForbidden, `{"message":"blocked"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad email"}`, "invalid_input"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := kickboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := kickboxExecute(executor, "kickbox.verify_email", map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestKickboxExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json": `not json`,
		"array":    `[]`,
		"empty":    ``,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := kickboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := kickboxExecute(executor, "kickbox.verify_email", map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestKickboxExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := kickboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := kickboxExecute(executor, "kickbox.verify_email", map[string]any{"email": "user@example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
