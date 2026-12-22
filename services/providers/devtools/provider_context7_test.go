package devtools

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const context7TestCredentials = `{"apiKey":"secret"}`

func newContext7TestExecutor(t *testing.T, handler http.HandlerFunc) *Context7Executor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &Context7Executor{Client: server.Client(), BaseURL: server.URL}
}

func TestContext7SearchLibraries(t *testing.T) {
	t.Parallel()

	executor := newContext7TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/libs/search" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		query := r.URL.Query()
		if query.Get("libraryName") != "next.js" || query.Get("query") != "routing" || query.Get("fast") != "true" {
			t.Fatalf("query = %#v", query)
		}
		_, _ = w.Write([]byte(`{"results":[{"id":"/vercel/next.js","title":"Next.js"}],"searchFilterApplied":false}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "context7.search_libraries",
		Credentials: context7TestCredentials,
		Input:       map[string]any{"libraryName": "next.js", "query": "routing", "fast": true},
	})
	if err != nil {
		t.Fatalf("search_libraries: %v", err)
	}

	record := out.(map[string]any)
	if record["searchFilterApplied"] != false {
		t.Fatalf("output = %#v", record)
	}
	if results := record["results"].([]any); len(results) != 1 {
		t.Fatalf("results = %#v", results)
	}
}

func TestContext7GetDocumentationContext(t *testing.T) {
	t.Parallel()

	executor := newContext7TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/context" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("libraryId") != "/vercel/next.js" || query.Get("query") != "routing" || query.Get("type") != "json" {
			t.Fatalf("query = %#v", query)
		}
		if _, ok := query["fast"]; ok {
			t.Fatalf("fast sent = %#v", query["fast"])
		}
		_, _ = w.Write([]byte(`{"codeSnippets":[],"infoSnippets":[{"content":"docs","contentTokens":3}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "context7.get_documentation_context",
		Credentials: context7TestCredentials,
		Input:       map[string]any{"libraryId": "/vercel/next.js", "query": "routing"},
	})
	if err != nil {
		t.Fatalf("get_documentation_context: %v", err)
	}

	if snippets := out.(map[string]any)["infoSnippets"].([]any); len(snippets) != 1 {
		t.Fatalf("infoSnippets = %#v", snippets)
	}
}

func TestContext7InputValidation(t *testing.T) {
	t.Parallel()

	executor := newContext7TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{name: "missing libraryName", actionID: "context7.search_libraries", input: map[string]any{"query": "x"}},
		{name: "missing query", actionID: "context7.search_libraries", input: map[string]any{"libraryName": "x"}},
		{name: "missing libraryId", actionID: "context7.get_documentation_context", input: map[string]any{"query": "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: context7TestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestContext7CredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newContext7TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "context7.search_libraries",
			Credentials: credentials,
			Input:       map[string]any{"libraryName": "x", "query": "y"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestContext7UpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusAccepted, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusMovedPermanently, body: `{}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusPaymentRequired, body: `{"message":"pay"}`, code: "provider_error", want: http.StatusPaymentRequired},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, body: `{"error":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newContext7TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "context7.search_libraries",
				Credentials: context7TestCredentials,
				Input:       map[string]any{"libraryName": "x", "query": "y"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestContext7InvalidResponses(t *testing.T) {
	t.Parallel()

	executor := newContext7TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "context7.search_libraries",
		Credentials: context7TestCredentials,
		Input:       map[string]any{"libraryName": "x", "query": "y"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestContext7UnknownAction(t *testing.T) {
	t.Parallel()

	executor := newContext7TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "context7.other",
		Credentials: context7TestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
