package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wosExpandedTestCredentials = `{"apiKey":"wosx-secret"}`

func newWebOfScienceExpandedTestExecutor(t *testing.T, handler http.HandlerFunc) *webOfScienceExpandedExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWebOfScienceExpandedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWebOfScienceExpandedActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery, gotKey string
	executor := newWebOfScienceExpandedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotKey = r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("X-ApiKey")
		switch {
		case gotPath == "/":
			_, _ = w.Write([]byte(`{"QueryResult":{"QueryID":"Q1","RecordsSearched":5,"RecordsFound":2},"Data":{"Records":{"records":{"REC":[{"UID":"WOS:1","static_data":{"summary":{"titles":{"title":[{"type":"item","content":"Paper"}]},"names":{"name":[{"display_name":"Ada","role":"author"}]},"pub_info":{"pubyear":2020}}}}]}}}}`))
		case gotPath == "/citation-report/Q1":
			_, _ = w.Write([]byte(`{"Data":[{"ReportLevel":"WOS","TimesCited":"12","HValue":3}]}`))
		case strings.HasPrefix(gotPath, "/id/"):
			_, _ = w.Write([]byte(`{"QueryResult":{"RecordsFound":1},"Data":{"Records":{"records":{"REC":[{"UID":"WOS:1"}]}}}}`))
		case gotPath == "/citing" || gotPath == "/related":
			_, _ = w.Write([]byte(`{"QueryResult":{"RecordsFound":1},"Data":{"Records":{"records":{"REC":[{"UID":"WOS:2"}]}}}}`))
		case gotPath == "/references":
			_, _ = w.Write([]byte(`{"QueryResult":{"RecordsFound":1},"Data":[{"UID":"REF:1","citedAuthor":"Smith","year":2019}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "web_of_science_expanded.search_documents",
		Input:       map[string]any{"query": "TS=(ai)", "limit": 10, "language": "en"},
		Credentials: wosExpandedTestCredentials,
	})
	if err != nil || gotKey != "wosx-secret" || !strings.Contains(gotQuery, "usrQuery=TS%3D%28ai%29") || !strings.Contains(gotQuery, "optionView=SR") {
		t.Fatalf("search_documents: out=%#v err=%v query=%s", out, err, gotQuery)
	}
	documents := out.(map[string]any)["documents"].([]any)
	if len(documents) != 1 || documents[0].(map[string]any)["title"] != "Paper" || out.(map[string]any)["metadata"].(map[string]any)["nextFirstRecord"] != 2 {
		t.Fatalf("documents=%#v metadata=%#v", documents, out.(map[string]any)["metadata"])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "web_of_science_expanded.get_documents",
		Input:       map[string]any{"uids": []any{"WOS:1", "WOS:2"}, "recordDetail": "full"},
		Credentials: wosExpandedTestCredentials,
	})
	if err != nil || !strings.HasPrefix(gotPath, "/id/WOS%3A1,WOS%3A2") || !strings.Contains(gotQuery, "optionView=FR") {
		t.Fatalf("get_documents: out=%#v err=%v path=%s query=%s", out, err, gotPath, gotQuery)
	}

	for _, action := range []string{"web_of_science_expanded.list_citing_documents", "web_of_science_expanded.list_related_documents"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{"uid": "WOS:1"},
			Credentials: wosExpandedTestCredentials,
		})
		if err != nil || !strings.Contains(gotQuery, "uniqueId=WOS%3A1") || len(out.(map[string]any)["documents"].([]any)) != 1 {
			t.Fatalf("%s: out=%#v err=%v query=%s", action, out, err, gotQuery)
		}
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "web_of_science_expanded.list_cited_references",
		Input:       map[string]any{"uid": "WOS:1", "highlight": true},
		Credentials: wosExpandedTestCredentials,
	})
	if err != nil || gotPath != "/references" || !strings.Contains(gotQuery, "optionOther=HL%2BOn") {
		t.Fatalf("list_cited_references: out=%#v err=%v query=%s", out, err, gotQuery)
	}
	if out.(map[string]any)["references"].([]any)[0].(map[string]any)["citedAuthor"] != "Smith" {
		t.Fatalf("references=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "web_of_science_expanded.get_citation_report",
		Input:       map[string]any{"query": "TS=(ai)", "startYear": 2010, "endYear": 2020},
		Credentials: wosExpandedTestCredentials,
	})
	if err != nil || gotPath != "/citation-report/Q1" || !strings.Contains(gotQuery, "startYear=2010") {
		t.Fatalf("get_citation_report: out=%#v err=%v path=%s query=%s", out, err, gotPath, gotQuery)
	}
	if out.(map[string]any)["queryMetadata"].(map[string]any)["queryId"] != "Q1" ||
		out.(map[string]any)["reports"].([]any)[0].(map[string]any)["timesCited"] != float64(12) {
		t.Fatalf("citation report=%#v", out)
	}
}

func TestWebOfScienceExpandedValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWebOfScienceExpandedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"details":"bad wosx-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "web_of_science_expanded.search_documents",
		Input:       map[string]any{"query": "x", "publishTimeSpan": "2020", "modifiedTimeSpan": "2021"},
		Credentials: wosExpandedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "web_of_science_expanded.search_documents",
		Input:       map[string]any{"query": "x", "database": "WOS", "language": "fr"},
		Credentials: wosExpandedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science_expanded.get_documents", Input: map[string]any{},
		Credentials: wosExpandedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "web_of_science_expanded.get_citation_report",
		Input:       map[string]any{"query": "x", "startYear": 2020, "endYear": 2010},
		Credentials: wosExpandedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science_expanded.search_documents", Input: map[string]any{"query": "x"},
		Credentials: wosExpandedTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wosx-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "web_of_science_expanded.search_documents", Input: map[string]any{"query": "x"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "web_of_science_expanded.unknown", Credentials: wosExpandedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
