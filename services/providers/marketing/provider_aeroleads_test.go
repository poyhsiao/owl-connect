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

func aeroleadsTestExecutor(t *testing.T, handler http.HandlerFunc) *aeroleadsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAeroleadsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func aeroleadsExecute(executor *aeroleadsExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aeroleads.get_details_from_linkedin_url",
		Input:       input,
		Credentials: credentials,
	})
}

func TestAeroleadsExecutorQueriesAndNormalizes(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := aeroleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/get_linkedin_details" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":{"email":"a@b.co"},"successful":"true","message":"ok"}`)
	})

	out, err := aeroleadsExecute(executor, map[string]any{"linkedin_url": "https://www.linkedin.com/in/example"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("api_key") != "secret" || lastQuery.Get("linkedin_url") != "https://www.linkedin.com/in/example" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	data, _ := result["data"].(map[string]any)
	if data["email"] != "a@b.co" || result["successful"] != true || result["message"] != "ok" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAeroleadsExecutorStatusPayload(t *testing.T) {
	t.Parallel()
	executor := aeroleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"ok","email":"a@b.co"}`)
	})

	out, err := aeroleadsExecute(executor, map[string]any{"linkedin_url": "https://www.linkedin.com/in/example"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["successful"] != true {
		t.Fatalf("result = %#v", result)
	}
	data, _ := result["data"].(map[string]any)
	if data["email"] != "a@b.co" {
		t.Fatalf("data = %#v", data)
	}
}

func TestAeroleadsExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := aeroleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"linkedin_url": ""}, {"linkedin_url": 42}} {
		_, err := aeroleadsExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aeroleads.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAeroleadsExecutorUpstreamErrors(t *testing.T) {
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
		{"bad request", http.StatusBadRequest, `{"message":"bad url"}`, "invalid_input"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"failure payload", http.StatusOK, `{"successful":false,"message":"failed"}`, "invalid_input"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := aeroleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := aeroleadsExecute(executor, map[string]any{"linkedin_url": "https://www.linkedin.com/in/example"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAeroleadsExecutorMalformedResponses(t *testing.T) {
	t.Parallel()
	okExecutor := aeroleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	_, err := aeroleadsExecute(okExecutor, map[string]any{"linkedin_url": "https://x"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	errorExecutor := aeroleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `not json`)
	})
	_, err = aeroleadsExecute(errorExecutor, map[string]any{"linkedin_url": "https://x"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestAeroleadsExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := aeroleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := aeroleadsExecute(executor, map[string]any{"linkedin_url": "https://x"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
