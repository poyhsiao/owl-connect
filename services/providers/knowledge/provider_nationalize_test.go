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

func nationalizeTestExecutor(t *testing.T, handler http.HandlerFunc) *nationalizeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNationalizeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func nationalizeExecute(executor *nationalizeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestNationalizeExecutorQueries(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"name":"nguyen","count":123,"country":[{"country_id":"VN","probability":0.5}]}`)
	})

	out, err := nationalizeExecute(executor, "nationalize.predict_nationality", map[string]any{"name": "nguyen"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("apikey") != "secret" || lastQuery.Get("name") != "nguyen" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["name"] != "nguyen" {
		t.Fatalf("output = %#v", out)
	}
}

func TestNationalizeExecutorBatch(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `[{"name":"nguyen"},{"name":"smith"}]`)
	})

	out, err := nationalizeExecute(executor, "nationalize.predict_nationality_batch", map[string]any{"names": []any{"nguyen", "smith"}}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got := lastQuery["name[]"]; len(got) != 2 || got[0] != "nguyen" || got[1] != "smith" {
		t.Fatalf("name[] = %v", got)
	}
	if lastQuery.Get("apikey") != "secret" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	predictions, ok := result["predictions"].([]any)
	if !ok || len(predictions) != 2 {
		t.Fatalf("predictions = %#v", result["predictions"])
	}
}

func TestNationalizeExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"name": ""},
		{"name": 42},
	} {
		_, err := nationalizeExecute(executor, "nationalize.predict_nationality", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, input := range []map[string]any{
		{},
		{"names": []any{}},
		{"names": []any{"ok", ""}},
		{"names": "nguyen"},
	} {
		_, err := nationalizeExecute(executor, "nationalize.predict_nationality_batch", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "nationalize.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestNationalizeExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"error":"boom"}`, "provider_error"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"Invalid API key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `plain text failure`, "provider_error"},
		{"error on success status", http.StatusOK, `{"error":"quota"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := nationalizeExecute(executor, "nationalize.predict_nationality", map[string]any{"name": "nguyen"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestNationalizeExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	executor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})

	_, err := nationalizeExecute(executor, "nationalize.predict_nationality", map[string]any{"name": "nguyen"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	batchExecutor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"name":"nguyen"}]`)
	})
	_, err = nationalizeExecute(batchExecutor, "nationalize.predict_nationality_batch", map[string]any{"names": []any{"nguyen", "smith"}}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	itemExecutor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `["not-a-record"]`)
	})
	_, err = nationalizeExecute(itemExecutor, "nationalize.predict_nationality_batch", map[string]any{"names": []any{"nguyen"}}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestNationalizeExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := nationalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := nationalizeExecute(executor, "nationalize.predict_nationality", map[string]any{"name": "nguyen"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
