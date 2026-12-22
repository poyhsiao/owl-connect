package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const valyuTestCredentials = `{"apiKey":"test-key"}`

func newValyuTestExecutor(t *testing.T, handler http.HandlerFunc) *valyuExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewValyuExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestValyuSearch(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newValyuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		if r.Method != http.MethodPost || r.URL.Path != "/v1/search" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{
			"success":true,"error":null,"tx_id":"tx-1","query":"q","total_deduction_dollars":0.01,"total_characters":20,
			"results_by_source":{"web":1},
			"results":[{"id":"r1","title":"T","url":"https://example.com","content":"body","description":"desc",
				"source":"web","price":0.01,"length":4,"relevance_score":0.9,"data_type":"unstructured",
				"source_type":"website","authors":["Ada",7],"metadata":{"k":1}}]
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "valyu.search",
		Input: map[string]any{
			"query":              "hello",
			"max_num_results":    float64(3),
			"search_type":        "web",
			"source_biases":      map[string]any{"example.com": float64(2)},
			"included_sources":   []any{"example.com"},
			"source_biases_note": "ignored",
			"fast_mode":          true,
		},
		Credentials: valyuTestCredentials,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
	if gotBody["query"] != "hello" || gotBody["max_num_results"] != float64(3) || gotBody["fast_mode"] != true {
		t.Fatalf("body = %#v", gotBody)
	}
	if _, ok := gotBody["source_biases_note"]; ok {
		t.Fatalf("unknown field forwarded: %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["success"] != true || payload["tx_id"] != "tx-1" {
		t.Fatalf("payload = %#v", payload)
	}
	if _, ok := payload["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", payload["raw"])
	}
	result := payload["results"].([]any)[0].(map[string]any)
	if result["title"] != "T" || result["relevance_score"] != 0.9 || result["data_type"] != "unstructured" {
		t.Fatalf("result = %#v", result)
	}
	if authors := result["authors"].([]any); len(authors) != 2 || authors[1] != "7" {
		t.Fatalf("authors = %#v", result["authors"])
	}
	if result["description"] != "desc" {
		t.Fatalf("description = %#v", result["description"])
	}
	if counts := payload["results_by_source"].(map[string]any); counts["web"] != float64(1) {
		t.Fatalf("results_by_source = %#v", counts)
	}
}

func TestValyuNormalizationDefaults(t *testing.T) {
	t.Parallel()

	executor := newValyuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"results":[{"description":null}],"results_by_source":"nope"}`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "valyu.search", Input: map[string]any{"query": "q"}, Credentials: valyuTestCredentials,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	payload := out.(map[string]any)
	if counts := payload["results_by_source"].(map[string]any); len(counts) != 0 {
		t.Fatalf("results_by_source = %#v", counts)
	}
	result := payload["results"].([]any)[0].(map[string]any)
	if description, ok := result["description"]; !ok || description != nil {
		t.Fatalf("description = %#v", result["description"])
	}
	if _, ok := result["title"]; ok {
		t.Fatalf("title should be omitted: %#v", result)
	}
}

func TestValyuInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newValyuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "valyu.search", Input: map[string]any{"query": " "}, Credentials: valyuTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "valyu.search", Input: map[string]any{"query": "q"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestValyuMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, body := range []string{``, `[]`, `{"results":[1]}`} {
		executor := newValyuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "valyu.search", Input: map[string]any{"query": "q"}, Credentials: valyuTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	}
}

func TestValyuUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", 502},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "provider_error", 502},
		{"payment required", http.StatusPaymentRequired, `{"error":"no credits"}`, "provider_error", 402},
		{"bad request", http.StatusBadRequest, `{"message":"bad query"}`, "invalid_input", 422},
		{"unprocessable", http.StatusUnprocessableEntity, ``, "invalid_input", 422},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newValyuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "valyu.search", Input: map[string]any{"query": "q"}, Credentials: valyuTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestValyuUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewValyuExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "valyu.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
