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

func trawlingwebTestExecutor(t *testing.T, handler http.HandlerFunc) *trawlingwebExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTrawlingwebExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func trawlingwebExecute(executor *trawlingwebExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "trawlingweb.search_news",
		Input:       input,
		Credentials: credentials,
	})
}

func TestTrawlingwebExecutorQueriesAndNormalizes(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := trawlingwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"response":{"data":[{"id":"1","title":"T"}],"requestLeft":"9","totalResults":100,"restResults":99,"next":"https://api.trawlingweb.com/?ts=100&tsi=200&token=secret"}}`)
	})

	out, err := trawlingwebExecute(executor, map[string]any{
		"query":             "go",
		"countryPreference": "ES",
		"fromTimestamp":     100,
		"toTimestamp":       200,
		"size":              5,
		"sortBy":            "crawled",
		"order":             "desc",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("token") != "secret" || lastQuery.Get("q") != "go" || lastQuery.Get("country_pref") != "es" || lastQuery.Get("format") != "json" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("ts") != "100" || lastQuery.Get("tsi") != "200" || lastQuery.Get("size") != "5" || lastQuery.Get("sort") != "crawled" || lastQuery.Get("order") != "desc" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["requestLeft"] != 9 || result["totalResults"] != 100 || result["restResults"] != 99 {
		t.Fatalf("counters = %#v", result)
	}
	cursor, _ := result["nextCursor"].(map[string]any)
	if cursor["fromTimestamp"] != 100 || cursor["toTimestamp"] != 200 {
		t.Fatalf("nextCursor = %#v", result["nextCursor"])
	}
}

func TestTrawlingwebExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := trawlingwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"query": "go"},
		{"countryPreference": "es"},
		{"query": "", "countryPreference": "es"},
		{"query": "go", "countryPreference": ""},
		{"query": "go", "countryPreference": "es", "size": 1.5},
	} {
		_, err := trawlingwebExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trawlingweb.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestTrawlingwebExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad query"}`, "invalid_input"},
		{"not found", http.StatusNotFound, `{"error":"missing"}`, "invalid_input"},
		{"unprocessable", http.StatusUnprocessableEntity, `{"response":{"message":"bad"}}`, "invalid_input"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := trawlingwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := trawlingwebExecute(executor, map[string]any{"query": "go", "countryPreference": "es"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestTrawlingwebExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json":      `not json`,
		"missing":       `{}`,
		"data not list": `{"response":{"data":{}}}`,
		"empty":         ``,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := trawlingwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := trawlingwebExecute(executor, map[string]any{"query": "go", "countryPreference": "es"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestTrawlingwebExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := trawlingwebTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := trawlingwebExecute(executor, map[string]any{"query": "go", "countryPreference": "es"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
