package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

type europePmcTestResponse struct {
	Status      int
	Body        string
	ContentType string
}

// europePmcTestHarness serves all three Europe PMC hosts from one httptest
// server and records the last request for assertions.

type europePmcTestHarness struct {
	executor    *europePMCExecutor
	responses   map[string]europePmcTestResponse
	lastPath    string
	lastRawPath string
	lastQuery   url.Values
	lastMethod  string
	lastBody    string
}

func newEuropePmcTestHarness(t *testing.T) *europePmcTestHarness {
	t.Helper()

	harness := &europePmcTestHarness{responses: map[string]europePmcTestResponse{}}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		harness.lastPath = r.URL.Path
		harness.lastRawPath = r.URL.EscapedPath()
		harness.lastQuery = r.URL.Query()
		harness.lastMethod = r.Method
		harness.lastBody = string(body)
		response, ok := harness.responses[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if response.ContentType != "" {
			w.Header().Set("content-type", response.ContentType)
		}
		w.WriteHeader(response.Status)
		_, _ = io.WriteString(w, response.Body)
	})
	t.Cleanup(server.Close)

	harness.executor = NewEuropePMCExecutor()
	harness.executor.client = server.Client()
	harness.executor.apiBaseURL = server.URL + "/rest"
	harness.executor.annotationsBaseURL = server.URL + "/annotations"
	harness.executor.grantsBaseURL = server.URL + "/grist"

	return harness
}

func (h *europePmcTestHarness) respond(path string, status int, body string) {
	h.responses[path] = europePmcTestResponse{Status: status, Body: body}
}

func (h *europePmcTestHarness) execute(t *testing.T, action string, input map[string]any) any {
	t.Helper()

	out, err := h.executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: action, Input: input},
	)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}

	return out
}

func TestEuropePMCExecutorPublicationActions(t *testing.T) {
	t.Parallel()
	h := newEuropePmcTestHarness(t)

	h.respond("/rest/search", http.StatusOK, `{
		"version": "6.9",
		"hitCount": "3",
		"nextCursorMark": "AoE=",
		"request": {"queryString": "malaria"},
		"resultList": {"result": [{
			"id": "123", "source": "MED", "pmid": "123", "pmcid": "PMC1", "doi": "10.1/x",
			"title": "Paper", "authorString": "A B",
			"journalInfo": {"yearOfPublication": "2020", "printPublicationDate": "2020-01-02",
				"journal": {"title": "Journal", "medlineAbbreviation": "J Med", "isoabbreviation": "J"}},
			"pubYear": "2019", "firstPublicationDate": "2019-12-01", "abstractText": "<p>A</p>",
			"citedByCount": "7", "isOpenAccess": "Y", "inEPMC": "N", "hasReferences": "yes"
		}]}
	}`)
	out := h.execute(t, "europe_pmc.search_publications", map[string]any{
		"query": " malaria ", "resultType": "core", "synonym": true,
		"cursorMark": "*", "pageSize": float64(50), "sort": "CITED desc",
	})
	page := out.(map[string]any)
	if page["hitCount"] != 3 || page["nextCursorMark"] != "AoE=" || page["version"] != "6.9" {
		t.Fatalf("page = %#v", page)
	}
	if request := page["request"].(map[string]any); request["queryString"] != "malaria" {
		t.Fatalf("request = %#v", request)
	}
	publication := page["publications"].([]any)[0].(map[string]any)
	if publication["id"] != "123" || publication["source"] != "MED" {
		t.Fatalf("publication = %#v", publication)
	}
	if publication["journalTitle"] != "Journal" || publication["journalAbbreviation"] != "J Med" {
		t.Fatalf("journal = %#v", publication)
	}
	if publication["publicationYear"] != 2019 || publication["publicationDate"] != "2019-12-01" {
		t.Fatalf("dates = %#v", publication)
	}
	if publication["citedByCount"] != 7 || publication["isOpenAccess"] != true ||
		publication["hasFullText"] != false ||
		publication["hasReferences"] != true {
		t.Fatalf("flags = %#v", publication)
	}
	if publication["europePmcUrl"] != "https://europepmc.org/article/MED/123" {
		t.Fatalf("url = %v", publication["europePmcUrl"])
	}
	if raw := publication["raw"].(map[string]any); raw["title"] != "Paper" {
		t.Fatalf("raw = %#v", raw)
	}
	if len(page["rawResults"].([]map[string]any)) != 1 {
		t.Fatalf("rawResults = %#v", page["rawResults"])
	}
	for key, want := range map[string]string{
		"query": "malaria", "resultType": "core", "synonym": "Y", "cursorMark": "*",
		"pageSize": "50", "sort": "CITED desc", "format": "json",
	} {
		if got := h.lastQuery.Get(key); got != want {
			t.Fatalf("query %s = %q, want %q", key, got, want)
		}
	}

	h.respond("/rest/article/MED/123", http.StatusOK, `{
		"version": "6.9", "request": {},
		"result": {"id": "123", "source": "MED", "title": "Paper", "inEPMC": "Y", "isOpenAccess": "N"}
	}`)
	out = h.execute(t, "europe_pmc.get_publication", map[string]any{"source": "MED", "id": "123"})
	got := out.(map[string]any)
	if got["found"] != true {
		t.Fatalf("get_publication = %#v", got)
	}
	if publication := got["publication"].(map[string]any); publication["hasFullText"] != true ||
		publication["isOpenAccess"] != false {
		t.Fatalf("publication = %#v", publication)
	}
	if h.lastQuery.Get("resultType") != "core" || h.lastQuery.Get("format") != "json" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	h.respond("/rest/article/MED/999", http.StatusOK, `{"version": "6.9", "request": {}}`)
	got = h.execute(t, "europe_pmc.get_publication", map[string]any{"source": "MED", "id": "999"}).(map[string]any)
	if got["found"] != false || got["publication"] != nil {
		t.Fatalf("missing publication = %#v", got)
	}

	h.respond("/rest/MED/123/references", http.StatusOK, `{
		"version": "6.9", "hitCount": "1", "request": {"page": "1"},
		"referenceList": {"reference": [{"id": "9", "source": "MED", "title": "Ref", "pubYear": "2001", "match": "Y"}]}
	}`)
	related := h.execute(t, "europe_pmc.get_references", map[string]any{"source": "MED", "id": "123"}).(map[string]any)
	if related["page"] != 1 || related["pageSize"] != 25 || related["hitCount"] != 1 {
		t.Fatalf("references = %#v", related)
	}
	if reference := related["references"].([]any)[0].(map[string]any); reference["matched"] != true ||
		reference["publicationYear"] != 2001 {
		t.Fatalf("reference = %#v", reference)
	}

	h.respond(
		"/rest/MED/123/citations",
		http.StatusOK,
		`{"version": "6.9", "hitCount": "0", "citationList": {"citation": []}}`,
	)
	citations := h.execute(t, "europe_pmc.get_citations", map[string]any{
		"source": "MED", "id": "123", "page": float64(2), "pageSize": float64(10),
	}).(map[string]any)
	if citations["page"] != 2 || citations["pageSize"] != 10 {
		t.Fatalf("citations = %#v", citations)
	}
	if h.lastQuery.Get("page") != "2" || h.lastQuery.Get("pageSize") != "10" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	h.respond("/rest/MED/123/datalinks", http.StatusOK, `{
		"version": "6.9", "hitCount": "2", "request": {},
		"dataLinkList": {"Category": [{"name": "ACCESSION", "links": [{"url": "u"}]}]}
	}`)
	links := h.execute(t, "europe_pmc.get_data_links", map[string]any{
		"source": "MED", "id": "123", "category": "ACCESSION", "tags": []any{"a", "b"}, "sectionLimit": float64(5),
	}).(map[string]any)
	if len(links["categories"].([]map[string]any)) != 1 || links["hitCount"] != 2 {
		t.Fatalf("data links = %#v", links)
	}
	if h.lastQuery.Get("tags") != "a,b" || h.lastQuery.Get("sectionLimit") != "5" ||
		h.lastQuery.Get("category") != "ACCESSION" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	const xml = `<article><p>café</p></article>`
	h.responses["/rest/PMC1/fullTextXML"] = europePmcTestResponse{
		Status:      http.StatusOK,
		Body:        xml,
		ContentType: "application/xml; charset=utf-8",
	}
	fullText := h.execute(t, "europe_pmc.get_full_text_xml", map[string]any{"pmcid": "PMC1"}).(map[string]any)
	if fullText["xml"] != xml || fullText["contentLength"] != 30 ||
		fullText["contentType"] != "application/xml; charset=utf-8" {
		t.Fatalf("full text = %#v", fullText)
	}

	h.respond("/rest/evaluations/MED/123", http.StatusOK, `{
		"version": "6.9",
		"evaluationList": {"evaluation": [{"id": "5", "title": "Eval", "evaluatorsList": {"evaluator": [{"name": "Reviewer"}]}}]}
	}`)
	evaluations := h.execute(t, "europe_pmc.get_evaluations", map[string]any{"source": "MED", "id": "123"}).(map[string]any)
	evaluation := evaluations["evaluations"].([]any)[0].(map[string]any)
	if evaluation["id"] != 5 || evaluation["title"] != "Eval" {
		t.Fatalf("evaluation = %#v", evaluation)
	}
	if len(evaluation["evaluators"].([]map[string]any)) != 1 {
		t.Fatalf("evaluators = %#v", evaluation["evaluators"])
	}

	h.respond("/rest/status-update-search", http.StatusOK, `{
		"metrics": {"total": "2"},
		"articlesWithStatusUpdate": [{
			"src": "MED", "extId": "123", "title": "T", "firstPublishDate": "2020-01-01",
			"statusUpdates": ["published", "retracted"], "links": [{"url": "u"}]
		}]
	}`)
	status := h.execute(t, "europe_pmc.check_article_status", map[string]any{
		"ids": []any{map[string]any{"source": "MED", "id": "123"}, map[string]any{"source": "PPR", "id": "P1"}},
	}).(map[string]any)
	if h.lastMethod != http.MethodPost {
		t.Fatalf("method = %s", h.lastMethod)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(h.lastBody), &sent); err != nil {
		t.Fatalf("body %q: %v", h.lastBody, err)
	}
	sentIds := sent["ids"].([]any)
	if len(sentIds) != 2 || sentIds[0].(map[string]any)["src"] != "MED" ||
		sentIds[1].(map[string]any)["extId"] != "P1" {
		t.Fatalf("sent = %#v", sent)
	}
	if status["metrics"].(map[string]any)["total"] != "2" {
		t.Fatalf("metrics = %#v", status["metrics"])
	}
	update := status["updates"].([]any)[0].(map[string]any)
	if update["externalId"] != "123" || len(update["statusUpdates"].([]string)) != 2 ||
		len(update["links"].([]map[string]any)) != 1 {
		t.Fatalf("update = %#v", update)
	}
}

func TestEuropePMCExecutorAnnotationActions(t *testing.T) {
	t.Parallel()
	h := newEuropePmcTestHarness(t)

	h.respond("/annotations/annotationsByArticleIds", http.StatusOK, `[{
		"source": "MED", "extId": "1", "pmcid": "PMC1", "fullTextIdList": ["PMC1"],
		"annotations": [{"id": "a1", "type": "Gene", "subType": "disease", "tags": [{"name": "BRCA1", "uri": "http://x"}]}]
	}]`)
	out := h.execute(t, "europe_pmc.get_annotations_by_articles", map[string]any{
		"articles": []any{
			map[string]any{"source": "MED", "id": "1"},
			map[string]any{"source": "PMC", "id": "2"},
		},
		"types":     []any{"Gene"},
		"providers": []any{"Europe PMC"},
	})
	article := out.(map[string]any)["articles"].([]any)[0].(map[string]any)
	if article["externalId"] != "1" || article["pmcid"] != "PMC1" ||
		len(article["fullTextIds"].([]string)) != 1 {
		t.Fatalf("article = %#v", article)
	}
	annotation := article["annotations"].([]any)[0].(map[string]any)
	if annotation["subtype"] != "disease" {
		t.Fatalf("annotation = %#v", annotation)
	}
	if tag := annotation["tags"].([]map[string]any)[0]; tag["name"] != "BRCA1" ||
		tag["uri"] != "http://x" {
		t.Fatalf("tag = %#v", tag)
	}
	if ids := h.lastQuery["articleIds"]; len(ids) != 2 || ids[0] != "MED:1" || ids[1] != "PMC:2" {
		t.Fatalf("articleIds = %#v", ids)
	}
	if h.lastQuery["type"][0] != "Gene" || h.lastQuery["provider"][0] != "Europe PMC" ||
		h.lastQuery.Get("format") != "JSON" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	h.respond("/annotations/annotationsByEntity", http.StatusOK, `{
		"cursorMark": 3, "nextCursorMark": "4",
		"articles": [{"source": "MED", "extId": "1", "annotations": []}]
	}`)
	result := h.execute(t, "europe_pmc.search_annotations_by_entity", map[string]any{
		"entity": "BRCA1", "cursorMark": float64(3), "pageSize": float64(10),
	}).(map[string]any)
	if result["cursorMark"] != float64(3) || result["nextCursorMark"] != float64(4) ||
		len(result["articles"].([]any)) != 1 {
		t.Fatalf("entity result = %#v", result)
	}
	if h.lastQuery.Get("entity") != "BRCA1" || h.lastQuery.Get("filter") != "1" ||
		h.lastQuery.Get("cursorMark") != "3" || h.lastQuery.Get("pageSize") != "10" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	h.respond("/annotations/annotationsByRelationship", http.StatusOK, `{}`)
	h.execute(t, "europe_pmc.search_annotations_by_relationship", map[string]any{
		"firstEntity": "A", "secondEntity": "B", "onlyMatchingAnnotations": false,
	})
	if h.lastQuery.Get("firstEntity") != "A" || h.lastQuery.Get("secondEntity") != "B" ||
		h.lastQuery.Get("filter") != "0" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	h.respond("/annotations/annotationsByProvider", http.StatusOK, `{}`)
	h.execute(
		t,
		"europe_pmc.search_annotations_by_provider",
		map[string]any{"provider": "Europe PMC"},
	)
	if h.lastQuery.Get("provider") != "Europe PMC" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	_, err := h.executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "europe_pmc.search_annotations_by_section_or_type", Input: map[string]any{},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	h.respond("/annotations/annotationsBySectionAndOrType", http.StatusOK, `{}`)
	h.execute(t, "europe_pmc.search_annotations_by_section_or_type", map[string]any{
		"type": "Gene", "subtype": "disease", "section": "INTRO",
	})
	if h.lastQuery.Get("type") != "Gene" || h.lastQuery.Get("subType") != "disease" ||
		h.lastQuery.Get("section") != "INTRO" {
		t.Fatalf("query = %v", h.lastQuery)
	}
}

func TestEuropePMCExecutorGrantAction(t *testing.T) {
	t.Parallel()
	h := newEuropePmcTestHarness(t)

	h.respond("/grist/get/query=malaria study&resultType=lite&page=2&format=json", http.StatusOK, `{
		"HitCount": "2",
		"Request": {"Query": "malaria", "ResultType": "core", "Page": "3"},
		"RecordList": {"Record": [{
			"Grant": {
				"Id": "G1", "Doi": "10/x", "Title": "Grant",
				"Abstract": [{"value": "abstract", "Language": "en", "Type": "scientific"}],
				"Funder": {"Name": "Wellcome", "FundRefID": "10/f"},
				"Type": "grant", "Category": ["c1", "c2"], "Stream": "s",
				"StartDate": "2020", "EndDate": "2021", "Amount": {"value": "1000.5", "Currency": "GBP"}
			},
			"Person": [{"GivenName": "Jane", "FamilyName": "Smith", "Initials": "JS", "Title": "Dr",
				"Alias": [{"Source": "orcid", "value": "0000-1"}]}],
			"Institution": {"Name": "Uni", "RORID": "r1", "RorOfficialName": "University"}
		}]}
	}`)
	out := h.execute(t, "europe_pmc.search_grants", map[string]any{"query": "malaria study", "page": float64(2)}).(map[string]any)
	if h.lastRawPath != "/grist/get/query=malaria%20study&resultType=lite&page=2&format=json" {
		t.Fatalf("path = %q", h.lastRawPath)
	}
	if out["hitCount"] != 2 || out["query"] != "malaria" || out["resultType"] != "core" ||
		out["page"] != 3 {
		t.Fatalf("grant page = %#v", out)
	}
	grant := out["grants"].([]any)[0].(map[string]any)
	if grant["amount"] != 1000.5 || grant["currency"] != "GBP" ||
		grant["funderName"] != "Wellcome" {
		t.Fatalf("grant = %#v", grant)
	}
	if len(grant["categories"].([]string)) != 2 ||
		grant["abstracts"].([]map[string]any)[0]["text"] != "abstract" {
		t.Fatalf("grant detail = %#v", grant)
	}
	if investigator := grant["investigators"].([]map[string]any)[0]; investigator["orcid"] != "0000-1" ||
		investigator["familyName"] != "Smith" {
		t.Fatalf("investigator = %#v", investigator)
	}
	if institution := grant["institutions"].([]map[string]any)[0]; institution["rorId"] != "r1" {
		t.Fatalf("institution = %#v", institution)
	}
}

func TestEuropePMCExecutorErrorMapping(t *testing.T) {
	t.Parallel()
	h := newEuropePmcTestHarness(t)
	ctx := context.Background()

	_, err := h.executor.Execute(ctx, contract.ExecuteRequest{ActionID: "europe_pmc.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	_, err = h.executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "europe_pmc.search_publications", Input: map[string]any{}},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, testCase := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message": "slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error": "bad key"}`, "provider_error"},
		{http.StatusForbidden, `{"message": "forbidden"}`, "provider_error"},
		{http.StatusInternalServerError, ``, "provider_error"},
	} {
		h.respond("/rest/search", testCase.status, testCase.body)
		_, err = h.executor.Execute(
			ctx,
			contract.ExecuteRequest{
				ActionID: "europe_pmc.search_publications",
				Input:    map[string]any{"query": "x"},
			},
		)
		providertest.AssertRuntimeCode(t, err, testCase.code)
		if testCase.status == http.StatusUnauthorized {
			var runtimeError *contract.RuntimeError
			if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway ||
				runtimeError.Message != "bad key" {
				t.Fatalf("401 error = %v", err)
			}
		}
	}

	h.respond("/rest/search", http.StatusOK, `not json`)
	_, err = h.executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "europe_pmc.search_publications",
			Input:    map[string]any{"query": "x"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	h.respond("/rest/PMC1/fullTextXML", http.StatusOK, `not xml`)
	_, err = h.executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "europe_pmc.get_full_text_xml",
			Input:    map[string]any{"pmcid": "PMC1"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	h.respond("/annotations/annotationsByArticleIds", http.StatusOK, `[{"extId": "1"}]`)
	_, err = h.executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "europe_pmc.get_annotations_by_articles",
		Input:    map[string]any{"articles": []any{map[string]any{"source": "MED", "id": "1"}}},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	h.respond(
		"/grist/get/query=x&resultType=lite&page=1&format=json",
		http.StatusOK,
		`{"RecordList": {}}`,
	)
	_, err = h.executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "europe_pmc.search_grants", Input: map[string]any{"query": "x"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
