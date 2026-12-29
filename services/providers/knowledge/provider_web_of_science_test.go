package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const webOfScienceTestCredentials = `{"apiKey":"wos-secret"}`

func newWebOfScienceTestExecutor(t *testing.T, handler http.HandlerFunc) *webOfScienceExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWebOfScienceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWebOfScienceActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotKey, gotQuery string
	executor := newWebOfScienceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey, gotQuery = r.URL.EscapedPath(), r.Header.Get("X-ApiKey"), r.URL.RawQuery
		switch {
		case gotPath == "/documents":
			_, _ = w.Write([]byte(`{"metadata":{"total":1,"page":1,"limit":10},"hits":[{"uid":"WOS:1","title":"A paper"}]}`))
		case strings.HasPrefix(gotPath, "/documents/"):
			_, _ = w.Write([]byte(`{"uid":"WOS:1","title":"A paper","types":["Article"]}`))
		case gotPath == "/journals":
			_, _ = w.Write([]byte(`{"metadata":{"total":1},"hits":[{"id":"j1","name":"Nature","previousIssn":["1234"]}]}`))
		case strings.HasPrefix(gotPath, "/journals/"):
			_, _ = w.Write([]byte(`{"id":"j1","name":"Nature"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.search_documents",
		Input: map[string]any{
			"query": "bibliometrics", "limit": 10, "database": "WOS",
			"detail": "short", "timesCitedModifiedTimeSpan": "2020-2026",
		},
		Credentials: webOfScienceTestCredentials,
	})
	if err != nil || gotPath != "/documents" || gotKey != "wos-secret" {
		t.Fatalf("search_documents: out=%#v err=%v path=%s key=%s", out, err, gotPath, gotKey)
	}
	if !strings.Contains(gotQuery, "q=bibliometrics") || !strings.Contains(gotQuery, "tcModifiedTimeSpan=2020-2026") || !strings.Contains(gotQuery, "detail=short") {
		t.Fatalf("query=%s", gotQuery)
	}
	documents := out.(map[string]any)["documents"].([]any)
	if len(documents) != 1 || documents[0].(map[string]any)["uid"] != "WOS:1" || out.(map[string]any)["metadata"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("documents=%#v metadata=%#v", documents, out.(map[string]any)["metadata"])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.get_document", Input: map[string]any{"uid": "WOS:1"},
		Credentials: webOfScienceTestCredentials,
	})
	if err != nil || gotPath != "/documents/WOS%3A1" || out.(map[string]any)["document"].(map[string]any)["title"] != "A paper" {
		t.Fatalf("get_document: out=%#v err=%v path=%s", out, err, gotPath)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.search_journals", Input: map[string]any{"issn": "1355-008X"},
		Credentials: webOfScienceTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "issn=1355-008X") || out.(map[string]any)["journals"].([]any)[0].(map[string]any)["name"] != "Nature" {
		t.Fatalf("search_journals: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.get_journal", Input: map[string]any{"id": "j1"},
		Credentials: webOfScienceTestCredentials,
	})
	if err != nil || gotPath != "/journals/j1" || out.(map[string]any)["journal"].(map[string]any)["name"] != "Nature" {
		t.Fatalf("get_journal: out=%#v err=%v path=%s", out, err, gotPath)
	}
}

func TestWebOfScienceValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWebOfScienceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"details":"bad wos-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.search_documents",
		Input: map[string]any{
			"query": "x", "database": "WOK", "modifiedTimeSpan": "2020",
		},
		Credentials: webOfScienceTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.get_document", Input: map[string]any{}, Credentials: webOfScienceTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.get_journal", Input: map[string]any{"id": "j1"},
		Credentials: webOfScienceTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wos-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "web_of_science.get_journal", Input: map[string]any{"id": "j1"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science.unknown", Credentials: webOfScienceTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
