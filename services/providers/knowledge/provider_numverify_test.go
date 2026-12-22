package knowledge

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

func numverifyTestExecutor(t *testing.T, handler http.HandlerFunc) *numverifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNumverifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func numverifyExecute(executor *numverifyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestNumverifyExecutorValidatePhoneNumber(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := numverifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/validate" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"valid":true,"number":"14158586273","country_code":"US"}`)
	})

	out, err := numverifyExecute(executor, "numverify.validate_phone_number", map[string]any{"number": "14158586273", "country_code": "us"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("access_key") != "secret" || lastQuery.Get("number") != "14158586273" || lastQuery.Get("country_code") != "US" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["valid"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestNumverifyExecutorListCountries(t *testing.T) {
	t.Parallel()
	executor := numverifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/countries" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("access_key") != "secret" {
			t.Errorf("query = %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"US":{"country_name":"United States","dialling_code":"+1"}}`)
	})

	out, err := numverifyExecute(executor, "numverify.list_countries", map[string]any{}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	countries, ok := result["countries"].(map[string]any)
	if !ok || countries["US"] == nil {
		t.Fatalf("countries = %#v", result["countries"])
	}
}

func TestNumverifyExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := numverifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"number": ""},
		{"number": 42},
	} {
		_, err := numverifyExecute(executor, "numverify.validate_phone_number", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "numverify.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestNumverifyExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"invalid key", http.StatusOK, `{"success":false,"error":{"type":"invalid_access_key","info":"bad key"}}`, "provider_error"},
		{"rate limited", http.StatusOK, `{"success":false,"error":{"type":"usage_limit_reached","info":"quota"}}`, "rate_limited"},
		{"rate limit status", http.StatusTooManyRequests, `{}`, "rate_limited"},
		{"invalid number", http.StatusOK, `{"success":false,"error":{"type":"no_phone_number_provided","info":"number missing"}}`, "invalid_input"},
		{"server error", http.StatusInternalServerError, `{"error":{"info":"boom"}}`, "provider_error"},
		{"success false", http.StatusOK, `{"success":false}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := numverifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := numverifyExecute(executor, "numverify.validate_phone_number", map[string]any{"number": "14158586273"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestNumverifyExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json": `not json`,
		"array":    `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := numverifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := numverifyExecute(executor, "numverify.list_countries", map[string]any{}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestNumverifyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := numverifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := numverifyExecute(executor, "numverify.list_countries", map[string]any{}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
