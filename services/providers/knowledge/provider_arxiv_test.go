package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestArxivExecutorQueriesAndParsesAtom(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/query" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, arxivAtomFeed)
	})

	executor := NewArxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{ActionID: action, Input: input},
		)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		return result
	}

	result := execute("arxiv.search_papers", map[string]any{"query": "all:graphene"})
	if lastQuery.Get("search_query") != "all:graphene" || lastQuery.Get("start") != "0" ||
		lastQuery.Get("max_results") != "10" {
		t.Fatalf("search query = %v", lastQuery)
	}
	if result["totalResults"] != 2 || result["startIndex"] != 0 || result["itemsPerPage"] != 2 {
		t.Fatalf("query metadata = %#v", result)
	}
	papers, _ := result["papers"].([]any)
	if len(papers) != 2 {
		t.Fatalf("papers = %#v", result["papers"])
	}
	first, _ := papers[0].(map[string]any)
	if first["id"] != "2301.00001v2" || first["baseId"] != "2301.00001" || first["version"] != 2 {
		t.Fatalf("paper id = %#v", first)
	}
	if first["title"] != "A Title with space" || first["summary"] != "An abstract" {
		t.Fatalf("paper text = %#v", first)
	}
	if authors, _ := first["authors"].([]string); strings.Join(
		authors,
		",",
	) != "Ada Lovelace,Alan Turing" {
		t.Fatalf("authors = %#v", first["authors"])
	}
	if categories, _ := first["categories"].([]string); strings.Join(
		categories,
		",",
	) != "cs.AI,cs.LG" {
		t.Fatalf("categories = %#v", first["categories"])
	}
	if first["primaryCategory"] != "cs.AI" || first["abstractUrl"] != "http://arxiv.org/abs/2301.00001v2" ||
		first["pdfUrl"] != "http://arxiv.org/pdf/2301.00001v2" || first["doi"] != "10.1000/xyz" ||
		first["journalRef"] != "J. Test 1" ||
		first["comment"] != "3 pages" {
		t.Fatalf("paper links = %#v", first)
	}
	second, _ := papers[1].(map[string]any)
	if second["version"] != nil || second["baseId"] != "2302.00002" || second["pdfUrl"] != nil ||
		second["doi"] != nil {
		t.Fatalf("second paper = %#v", second)
	}

	execute("arxiv.search_by_author", map[string]any{"author": "Ada Lovelace"})
	if lastQuery.Get("search_query") != `au:"Ada Lovelace"` {
		t.Fatalf("author query = %v", lastQuery)
	}
	execute("arxiv.search_by_title", map[string]any{"title": "graphene"})
	if lastQuery.Get("search_query") != "ti:graphene" {
		t.Fatalf("title query = %v", lastQuery)
	}
	execute("arxiv.search_by_abstract", map[string]any{"abstractQuery": "graph theory"})
	if lastQuery.Get("search_query") != `abs:"graph theory"` {
		t.Fatalf("abstract query = %v", lastQuery)
	}
	execute(
		"arxiv.search_by_all_fields",
		map[string]any{"query": "foo", "category": "cs.AI", "sortBy": "relevance"},
	)
	if lastQuery.Get("search_query") != "all:foo AND cat:cs.AI" ||
		lastQuery.Get("sortBy") != "relevance" {
		t.Fatalf("all fields query = %v", lastQuery)
	}

	single := execute("arxiv.get_paper", map[string]any{"id": "2301.00001"})
	if lastQuery.Get("id_list") != "2301.00001" || lastQuery.Get("max_results") != "1" ||
		single["found"] != true {
		t.Fatalf("get paper = %v %#v", lastQuery, single)
	}
	if paper, _ := single["paper"].(map[string]any); paper["id"] != "2301.00001v2" {
		t.Fatalf("get paper = %#v", single)
	}

	execute("arxiv.get_papers", map[string]any{"ids": []any{"2301.00001", "2302.00002"}})
	if lastQuery.Get("id_list") != "2301.00001,2302.00002" || lastQuery.Get("max_results") != "2" {
		t.Fatalf("get papers = %v", lastQuery)
	}

	execute(
		"arxiv.list_recent_papers",
		map[string]any{"category": "cs.AI", "start": float64(5), "maxResults": float64(3)},
	)
	if lastQuery.Get("search_query") != "cat:cs.AI" || lastQuery.Get("sortBy") != "submittedDate" ||
		lastQuery.Get(
			"sortOrder",
		) != "descending" || lastQuery.Get("start") != "5" || lastQuery.Get("max_results") != "3" {
		t.Fatalf("recent query = %v", lastQuery)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "arxiv.unknown"}); err != nil {
		providertest.AssertRuntimeCode(t, err, "action_not_found")
	}
}

func TestArxivExecutorMapsErrors(t *testing.T) {
	t.Parallel()
	status, body := http.StatusOK, arxivAtomFeed
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewArxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	call := func(action string, input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{ActionID: action, Input: input},
		)
		return err
	}

	providertest.AssertRuntimeCode(t, call("arxiv.search_papers", map[string]any{}), "invalid_input")
	providertest.AssertRuntimeCode(
		t,
		call("arxiv.search_papers", map[string]any{"query": "x", "start": float64(-1)}),
		"invalid_input",
	)
	providertest.AssertRuntimeCode(
		t,
		call("arxiv.search_papers", map[string]any{"query": "x", "maxResults": float64(101)}),
		"invalid_input",
	)
	providertest.AssertRuntimeCode(t, call("arxiv.get_papers", map[string]any{"ids": []any{}}), "invalid_input")
	providertest.AssertRuntimeCode(t, call("arxiv.search_by_all_fields", map[string]any{}), "invalid_input")

	status, body = http.StatusTooManyRequests, "slow down"
	providertest.AssertRuntimeCode(t, call("arxiv.search_papers", map[string]any{"query": "x"}), "rate_limited")

	status, body = http.StatusInternalServerError, "boom"
	providertest.AssertRuntimeCode(
		t,
		call("arxiv.search_papers", map[string]any{"query": "x"}),
		"provider_error",
	)

	status, body = http.StatusUnauthorized, "no"
	err := call("arxiv.search_papers", map[string]any{"query": "x"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("status = %v, want 502", err)
	}

	status, body = http.StatusOK, "not an atom feed"
	providertest.AssertRuntimeCode(
		t,
		call("arxiv.search_papers", map[string]any{"query": "x"}),
		"provider_error",
	)
}

const arxivAtomFeed = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opensearch="http://a9.com/-/spec/opensearch/1.1/" xmlns:arxiv="http://arxiv.org/schemas/atom">
  <title>ArXiv Query</title>
  <opensearch:totalResults>2</opensearch:totalResults>
  <opensearch:startIndex>0</opensearch:startIndex>
  <opensearch:itemsPerPage>2</opensearch:itemsPerPage>
  <entry>
    <id>http://arxiv.org/abs/2301.00001v2</id>
    <title>  A  Title
      with space </title>
    <summary>An
      abstract</summary>
    <published>2023-01-01T00:00:00Z</published>
    <updated>2023-01-02T00:00:00Z</updated>
    <author><name>Ada Lovelace</name></author>
    <author><name>Alan Turing</name></author>
    <link href="http://arxiv.org/abs/2301.00001v2" rel="alternate" type="text/html"/>
    <link href="http://arxiv.org/pdf/2301.00001v2" rel="related" type="application/pdf" title="pdf"/>
    <arxiv:primary_category term="cs.AI" scheme="http://arxiv.org/schemas/atom"/>
    <category term="cs.AI" scheme="http://arxiv.org/schemas/atom"/>
    <category term="cs.LG" scheme="http://arxiv.org/schemas/atom"/>
    <arxiv:doi>10.1000/xyz</arxiv:doi>
    <arxiv:journal_ref>J. Test 1</arxiv:journal_ref>
    <arxiv:comment>3 pages</arxiv:comment>
  </entry>
  <entry>
    <id>http://arxiv.org/abs/2302.00002</id>
    <title>Second</title>
    <summary>Second abstract</summary>
    <published>2023-02-01T00:00:00Z</published>
    <updated>2023-02-02T00:00:00Z</updated>
    <link href="http://arxiv.org/abs/2302.00002" rel="alternate"/>
  </entry>
</feed>`
