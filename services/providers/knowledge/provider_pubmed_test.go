package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pubmedTestXML = `<?xml version="1.0" encoding="UTF-8"?>
<PubmedArticleSet>
  <PubmedArticle>
    <MedlineCitation>
      <PMID>111</PMID>
      <Article>
        <Journal>
          <ISSN>1234-5678</ISSN>
          <JournalIssue>
            <Volume>10</Volume>
            <Issue>2</Issue>
            <PubDate><Year>2024</Year><Month>Mar</Month><Day>5</Day></PubDate>
          </JournalIssue>
          <Title>Journal of Tests</Title>
          <ISOAbbreviation>J Test</ISOAbbreviation>
        </Journal>
        <ArticleTitle>Alpha <i>beta</i> study</ArticleTitle>
        <Abstract>
          <AbstractText Label="BACKGROUND">First <b>section</b>.</AbstractText>
          <AbstractText NlmCategory="RESULTS">Second section.</AbstractText>
          <AbstractText Label="EMPTY">   </AbstractText>
        </Abstract>
        <AuthorList>
          <Author>
            <LastName>Doe</LastName>
            <ForeName>Jane</ForeName>
            <Identifier Source="ORCID">0000-0001</Identifier>
            <AffiliationInfo><Affiliation>Lab A</Affiliation></AffiliationInfo>
          </Author>
          <Author><CollectiveName>Group X</CollectiveName></Author>
          <Author><LastName>NoGiven</LastName></Author>
        </AuthorList>
        <Language>eng</Language>
        <PublicationTypeList><PublicationType>Journal Article</PublicationType></PublicationTypeList>
        <ELocationID EIdType="doi">10.1/fallback</ELocationID>
      </Article>
      <MeshHeadingList>
        <MeshHeading><DescriptorName>Humans</DescriptorName></MeshHeading>
      </MeshHeadingList>
      <KeywordList><Keyword>alpha</Keyword></KeywordList>
    </MedlineCitation>
    <PubmedData>
      <ArticleIdList>
        <ArticleId IdType="pubmed">111</ArticleId>
        <ArticleId IdType="doi">10.1/real</ArticleId>
        <ArticleId IdType="pmc">PMC99</ArticleId>
      </ArticleIdList>
    </PubmedData>
  </PubmedArticle>
  <PubmedBookArticle>
    <BookDocument>
      <PMID>222</PMID>
      <ArticleTitle>Book chapter</ArticleTitle>
      <Book>
        <Publisher>Pub</Publisher>
        <BookTitle>Big Book</BookTitle>
        <PubDate><MedlineDate>2020 Jan-Feb</MedlineDate></PubDate>
        <Volume>3</Volume>
      </Book>
      <Language>eng</Language>
      <PublicationType>Book</PublicationType>
    </BookDocument>
  </PubmedBookArticle>
</PubmedArticleSet>`

func TestPubmedExecutorSearchAndFetch(t *testing.T) {
	t.Parallel()
	var searchQuery, fetchQuery url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/esearch.fcgi":
			searchQuery = r.URL.Query()
			_, _ = io.WriteString(
				w,
				`{"esearchresult":{"count":"42","idlist":["111","222"],"querytranslation":"alpha[Title]"}}`,
			)
		case "/efetch.fcgi":
			fetchQuery = r.URL.Query()
			_, _ = io.WriteString(w, pubmedTestXML)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	executor := NewPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "pubmed.search_articles",
		Credentials: `{"apiKey":"secret"}`,
		Input: map[string]any{
			"query":                "alpha",
			"offset":               float64(5),
			"limit":                float64(2),
			"sort":                 "publication_date",
			"publicationDateRange": map[string]any{"from": "2020-01-01", "to": "2021-02-03"},
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for name, want := range map[string]string{
		"db": "pubmed", "tool": "openconnector", "term": "alpha", "retstart": "5", "retmax": "2",
		"sort": "pub date", "datetype": "pdat", "mindate": "2020/01/01", "maxdate": "2021/02/03",
		"retmode": "json", "api_key": "secret",
	} {
		if searchQuery.Get(name) != want {
			t.Fatalf(
				"esearch %s = %q, want %q (%s)",
				name,
				searchQuery.Get(name),
				want,
				searchQuery,
			)
		}
	}
	if fetchQuery.Get("id") != "111,222" || fetchQuery.Get("retmode") != "xml" ||
		fetchQuery.Get("api_key") != "secret" {
		t.Fatalf("efetch query = %s", fetchQuery)
	}

	result := out.(map[string]any)
	if result["total"] != 42 || result["offset"] != 5 || result["limit"] != 2 ||
		result["queryTranslation"] != "alpha[Title]" {
		t.Fatalf("search result = %#v", result)
	}
	articles := result["articles"].([]any)
	if len(articles) != 2 {
		t.Fatalf("articles = %d", len(articles))
	}
	article := articles[0].(map[string]any)
	if article["pmid"] != "111" || article["title"] != "Alpha beta study" ||
		article["publicationDate"] != "2024-03-05" {
		t.Fatalf("article = %#v", article)
	}
	if article["doi"] != "10.1/real" || article["pmcid"] != "PMC99" ||
		article["pubmedUrl"] != "https://pubmed.ncbi.nlm.nih.gov/111/" ||
		article["pmcUrl"] != "https://pmc.ncbi.nlm.nih.gov/articles/PMC99/" {
		t.Fatalf("identifiers = %#v", article)
	}
	journal := article["journal"].(map[string]any)
	if journal["title"] != "Journal of Tests" || journal["abbreviation"] != "J Test" ||
		journal["issn"] != "1234-5678" ||
		journal["volume"] != "10" ||
		journal["issue"] != "2" {
		t.Fatalf("journal = %#v", journal)
	}
	abstract := article["abstract"].([]any)
	if len(abstract) != 2 || abstract[0].(map[string]any)["label"] != "BACKGROUND" ||
		abstract[0].(map[string]any)["text"] != "First section." || abstract[1].(map[string]any)["label"] != "RESULTS" {
		t.Fatalf("abstract = %#v", abstract)
	}
	authors := article["authors"].([]any)
	if len(authors) != 3 || authors[0].(map[string]any)["name"] != "Jane Doe" ||
		authors[0].(map[string]any)["orcid"] != "0000-0001" ||
		authors[0].(map[string]any)["affiliations"].([]string)[0] != "Lab A" ||
		authors[1].(map[string]any)["name"] != "Group X" ||
		authors[1].(map[string]any)["orcid"] != nil ||
		authors[2].(map[string]any)["name"] != "NoGiven" {
		t.Fatalf("authors = %#v", authors)
	}
	if article["meshTerms"].([]string)[0] != "Humans" ||
		article["keywords"].([]string)[0] != "alpha" ||
		article["languages"].([]string)[0] != "eng" ||
		article["publicationTypes"].([]string)[0] != "Journal Article" {
		t.Fatalf("article fields = %#v", article)
	}

	book := articles[1].(map[string]any)
	if book["pmid"] != "222" || book["title"] != "Book chapter" ||
		book["publicationDate"] != "2020 Jan-Feb" ||
		book["pmcUrl"] != nil ||
		book["journal"].(map[string]any)["title"] != "Big Book" ||
		book["journal"].(map[string]any)["volume"] != "3" {
		t.Fatalf("book = %#v", book)
	}
}

func TestPubmedExecutorArticleAndLinkedActions(t *testing.T) {
	t.Parallel()
	var linkNames []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/elink.fcgi":
			linkNames = append(linkNames, r.URL.Query().Get("linkname"))
			switch r.URL.Query().Get("linkname") {
			case "pubmed_pubmed":
				_, _ = io.WriteString(
					w,
					`{"linksets":[{"linksetdbs":[{"linkname":"pubmed_pubmed","links":["111","222","333"]}]}]}`,
				)
			case "pubmed_pubmed_citedin":
				_, _ = io.WriteString(
					w,
					`{"linksets":[{"linksetdbs":[{"linkname":"pubmed_pubmed_citedin","links":["111","222"]}]}]}`,
				)
			case "pubmed_pubmed_refs":
				_, _ = io.WriteString(
					w,
					`{"linksets":[{"linksetdbs":[{"linkname":"pubmed_pubmed_refs","links":["222"]}]}]}`,
				)
			default:
				t.Errorf("unexpected linkname %s", r.URL.Query().Get("linkname"))
				w.WriteHeader(http.StatusNotFound)
			}
		case "/efetch.fcgi":
			_, _ = io.WriteString(w, pubmedTestXML)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	executor := NewPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	for name, request := range map[string]contract.ExecuteRequest{
		"related":  {ActionID: "pubmed.find_related_articles", Input: map[string]any{"pmid": "111", "limit": float64(1)}},
		"citing":   {ActionID: "pubmed.get_citing_articles", Input: map[string]any{"pmid": "111"}},
		"refs":     {ActionID: "pubmed.get_article_references", Input: map[string]any{"pmid": "111"}},
		"one":      {ActionID: "pubmed.get_article", Input: map[string]any{"pmid": "111"}},
		"multiple": {ActionID: "pubmed.get_articles", Input: map[string]any{"pmids": []any{"111", "999"}}},
	} {
		out, err := executor.Execute(ctx, request)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		result := out.(map[string]any)
		switch name {
		case "related":
			if result["sourcePmid"] != "111" || len(result["articles"].([]any)) != 2 {
				t.Fatalf("related = %#v", result)
			}
		case "citing", "refs":
			if result["sourcePmid"] != "111" || len(result["articles"].([]any)) == 0 {
				t.Fatalf("%s = %#v", name, result)
			}
		case "one":
			if result["found"] != true || result["article"].(map[string]any)["pmid"] != "111" {
				t.Fatalf("one = %#v", result)
			}
		case "multiple":
			notFound := result["notFoundPmids"].([]string)
			if len(notFound) != 1 || notFound[0] != "999" || len(result["articles"].([]any)) != 2 {
				t.Fatalf("multiple = %#v", result)
			}
		}
	}
	seenLinks := map[string]bool{}
	for _, name := range linkNames {
		seenLinks[name] = true
	}
	for _, name := range []string{"pubmed_pubmed", "pubmed_pubmed_citedin", "pubmed_pubmed_refs"} {
		if !seenLinks[name] {
			t.Fatalf("link names = %v, missing %s", linkNames, name)
		}
	}
}

func TestPubmedExecutorCitationAndIDConversion(t *testing.T) {
	t.Parallel()
	var matcherQuery, converterQuery url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/citmatch":
			matcherQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"success":true,"result":{"uids":[{"pubmed":"111"}]}}`)
		case "/idconv":
			converterQuery = r.URL.Query()
			_, _ = io.WriteString(
				w,
				`{"records":[{"requested-id":"10.1/x","pmid":111,"pmcid":"PMC1","doi":"10.1/x","errmsg":"partial"},{"requested-id":"unknown"}]}`,
			)
		case "/efetch.fcgi":
			_, _ = io.WriteString(w, pubmedTestXML)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	executor := NewPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.citationMatcherURL, executor.idConverterURL = server.URL+"/citmatch", server.URL+"/idconv"
	ctx := context.Background()

	out, err := executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "pubmed.match_citation",
			Input:    map[string]any{"citation": "Doe J. Alpha study. 2024"},
		},
	)
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if matcherQuery.Get("method") != "heuristic" ||
		matcherQuery.Get("raw-text") != "Doe J. Alpha study. 2024" {
		t.Fatalf("matcher query = %s", matcherQuery)
	}
	if result := out.(map[string]any); result["matched"] != true ||
		len(result["articles"].([]any)) != 2 {
		t.Fatalf("match = %#v", result)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "pubmed.convert_article_ids", Input: map[string]any{
			"ids": []any{"10.1/x", "unknown"}, "idType": "doi",
		}},
	)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if converterQuery.Get("ids") != "10.1/x,unknown" || converterQuery.Get("idtype") != "doi" ||
		converterQuery.Get("format") != "json" || converterQuery.Get("tool") != "openconnector" {
		t.Fatalf("converter query = %s", converterQuery)
	}
	records := out.(map[string]any)["records"].([]any)
	first := records[0].(map[string]any)
	if first["requestedId"] != "10.1/x" || first["pmid"] != "111" || first["pmcid"] != "PMC1" ||
		first["doi"] != "10.1/x" || first["mid"] != nil || first["error"] != "partial" {
		t.Fatalf("first record = %#v", first)
	}
	second := records[1].(map[string]any)
	if second["requestedId"] != "unknown" || second["pmid"] != nil || second["pmcid"] != nil ||
		second["error"] != nil {
		t.Fatalf("second record = %#v", second)
	}
}

func TestPubmedExecutorRetriesAndMapsErrors(t *testing.T) {
	t.Parallel()
	type reply struct {
		status     int
		retryAfter string
		body       string
	}
	replies := []reply{
		{status: http.StatusTooManyRequests, retryAfter: "2", body: `{"error":"slow down"}`},
		{status: http.StatusInternalServerError, body: `boom`},
		{status: http.StatusOK, body: pubmedTestXML},
	}
	var attempts int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		reply := replies[min(attempts, len(replies)-1)]
		attempts++
		if reply.retryAfter != "" {
			w.Header().Set("Retry-After", reply.retryAfter)
		}
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	})

	executor := NewPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	var delays []time.Duration
	executor.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}
	ctx := context.Background()
	execute := func() error {
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{ActionID: "pubmed.get_article", Input: map[string]any{"pmid": "111"}},
		)
		return err
	}

	if err := execute(); err != nil {
		t.Fatalf("retried request: %v", err)
	}
	if attempts != 3 || len(delays) != 2 || delays[0] != 2*time.Second ||
		delays[1] != 500*time.Millisecond {
		t.Fatalf("attempts = %d, delays = %v", attempts, delays)
	}

	replies = []reply{
		{status: http.StatusTooManyRequests, retryAfter: "60", body: `{"error":"slow"}`},
	}
	attempts = 0
	delays = nil
	err := execute()
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	if len(delays) != 2 || delays[0] != 30*time.Second || delays[1] != 30*time.Second {
		t.Fatalf("capped delays = %v", delays)
	}

	replies = []reply{{status: http.StatusUnauthorized, body: `{"error":"nope"}`}}
	attempts = 0
	err = execute()
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway ||
		runtimeError.Message != "nope" {
		t.Fatalf("401 error = %v", err)
	}

	replies = []reply{{status: http.StatusOK, body: `<PubmedArticleSet><PubmedArticle>`}}
	attempts = 0
	err = execute()
	providertest.AssertRuntimeCode(t, err, "provider_error")

	replies = []reply{{status: http.StatusOK, body: `<NotAnArticleSet/>`}}
	err = execute()
	providertest.AssertRuntimeCode(t, err, "provider_error")

	replies = []reply{{status: http.StatusOK, body: ``}}
	err = execute()
	providertest.AssertRuntimeCode(t, err, "provider_error")

	closed := providertest.NewProviderTestServer(t, func(http.ResponseWriter, *http.Request) {})
	closedURL := closed.URL
	closed.Close()
	executor.baseURL = closedURL
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "pubmed.get_article",
		Credentials: `{"apiKey":"transport-secret"}`,
		Input:       map[string]any{"pmid": "111"},
	})
	if err == nil || strings.Contains(err.Error(), "transport-secret") ||
		!strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("transport error leaked the key: %v", err)
	}
}

func TestPubmedExecutorValidatesInput(t *testing.T) {
	t.Parallel()
	executor := NewPubmedExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pubmed.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for name, request := range map[string]contract.ExecuteRequest{
		"missing query":   {ActionID: "pubmed.search_articles", Input: map[string]any{}},
		"bad sort":        {ActionID: "pubmed.search_articles", Input: map[string]any{"query": "x", "sort": "bogus"}},
		"negative offset": {ActionID: "pubmed.search_articles", Input: map[string]any{"query": "x", "offset": float64(-1)}},
		"large limit":     {ActionID: "pubmed.search_articles", Input: map[string]any{"query": "x", "limit": float64(51)}},
		"offset+limit":    {ActionID: "pubmed.search_articles", Input: map[string]any{"query": "x", "offset": float64(9999), "limit": float64(2)}},
		"range order":     {ActionID: "pubmed.search_articles", Input: map[string]any{"query": "x", "publicationDateRange": map[string]any{"from": "2024-01-02", "to": "2024-01-01"}}},
		"missing pmid":    {ActionID: "pubmed.get_article", Input: map[string]any{}},
		"bad pmid":        {ActionID: "pubmed.get_article", Input: map[string]any{"pmid": "12a"}},
		"empty pmids":     {ActionID: "pubmed.get_articles", Input: map[string]any{"pmids": []any{}}},
		"too many pmids":  {ActionID: "pubmed.get_articles", Input: map[string]any{"pmids": make([]any, 51)}},
		"bad limit":       {ActionID: "pubmed.find_related_articles", Input: map[string]any{"pmid": "1", "limit": float64(0)}},
		"missing citation": {
			ActionID: "pubmed.match_citation", Input: map[string]any{},
		},
		"empty ids":  {ActionID: "pubmed.convert_article_ids", Input: map[string]any{"ids": []any{}, "idType": "pmid"}},
		"bad idtype": {ActionID: "pubmed.convert_article_ids", Input: map[string]any{"ids": []any{"1"}, "idType": "isbn"}},
	} {
		if _, err := executor.Execute(context.Background(), request); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}
