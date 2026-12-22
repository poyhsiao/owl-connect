package geo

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

func geokeoTestExecutor(t *testing.T, handler http.HandlerFunc) *geokeoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGeokeoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func geokeoExecute(executor *geokeoExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestGeokeoExecutorForward(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := geokeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/geocode/v1/search.php" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"results":[{"formatted_address":"Taipei"}],"credits":"https://geokeo.com","status":"ok"}`)
	})

	out, err := geokeoExecute(executor, "geokeo.geocode_forward", map[string]any{"q": "Taipei", "country": "TW"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("api") != "secret" || lastQuery.Get("q") != "Taipei" || lastQuery.Get("country") != "TW" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["status"] != "ok" {
		t.Fatalf("output = %#v", out)
	}
}

func TestGeokeoExecutorReverse(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := geokeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/geocode/v1/reverse.php" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":"ZERO_RESULTS"}`)
	})

	if _, err := geokeoExecute(executor, "geokeo.geocode_reverse", map[string]any{"lat": 25.033, "lng": 121.5654}, `{"apiKey":"secret"}`); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("lat") != "25.033" || lastQuery.Get("lng") != "121.5654" {
		t.Fatalf("query = %v", lastQuery)
	}
}

func TestGeokeoExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := geokeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"q": ""}, {"q": 42}} {
		_, err := geokeoExecute(executor, "geokeo.geocode_forward", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, input := range []map[string]any{
		{"lat": 1},
		{"lat": "1", "lng": 2},
		{"lat": 1, "lng": "2"},
	} {
		_, err := geokeoExecute(executor, "geokeo.geocode_reverse", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "geokeo.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestGeokeoExecutorStatusErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusOK, `{"status":"OVER_QUERY_LIMIT"}`, "rate_limited"},
		{http.StatusOK, `{"status":"INVALID_REQUEST"}`, "invalid_input"},
		{http.StatusOK, `{"status":"ACCESS_DENIED"}`, "invalid_input"},
		{http.StatusOK, `{"status":"UNKNOWN_ERROR"}`, "provider_error"},
		{http.StatusInternalServerError, `{"status":"ok"}`, "provider_error"},
		{http.StatusBadRequest, `{}`, "provider_error"},
	}
	for _, test := range tests {
		executor := geokeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := geokeoExecute(executor, "geokeo.geocode_forward", map[string]any{"q": "Taipei"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestGeokeoExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	executor := geokeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})

	_, err := geokeoExecute(executor, "geokeo.geocode_forward", map[string]any{"q": "Taipei"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestGeokeoExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := geokeoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := geokeoExecute(executor, "geokeo.geocode_forward", map[string]any{"q": "Taipei"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
