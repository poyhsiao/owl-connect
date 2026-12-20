package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func assertRuntimeCode(t *testing.T, err error, code string) {
	t.Helper()

	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Code != code {
		t.Fatalf("error = %v, want runtime code %q", err, code)
	}
}

func TestIndieGoGoExecutorUsesPublicAPIPaths(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/api/public/projects/getActiveCrowdfundingProjects":
			_, _ = io.WriteString(w, `[{"projectName":"one"}]`)
		default:
			_, _ = io.WriteString(w, `{"name":"creator"}`)
		}
	}))
	defer server.Close()

	executor := newIndieGoGoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "indiegogo.get_creator",
		Input:    map[string]any{"urlName": "some creator"},
	})
	if err != nil {
		t.Fatalf("get_creator: %v", err)
	}
	creator, _ := out.(map[string]any)["creator"].(map[string]any)
	if creator["name"] != "creator" {
		t.Fatalf("creator = %#v", out)
	}

	if _, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "indiegogo.list_active_crowdfunding_projects"}); err != nil {
		t.Fatalf("list projects: %v", err)
	}

	if !strings.Contains(paths[0], "urlName=some+creator") {
		t.Fatalf("query was not forwarded: %s", paths[0])
	}
}

func TestGreyNoiseExecutorLookupAndBenign404(t *testing.T) {
	status := http.StatusOK
	body := `{"ip":"8.8.8.8","noise":true,"riot":false,"classification":"benign","message":"ok"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/community/8.8.8.8" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newGreyNoiseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "greynoise.lookup_ip", Input: map[string]any{"ip": "8.8.8.8"}})
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if record, _ := out.(map[string]any); record["classification"] != "benign" {
		t.Fatalf("out = %#v", out)
	}

	status, body = http.StatusNotFound, `{"ip":"8.8.8.8","noise":false,"riot":false}`
	out, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "greynoise.lookup_ip", Input: map[string]any{"ip": "8.8.8.8"}})
	if err != nil {
		t.Fatalf("benign 404: %v", err)
	}
	if record, _ := out.(map[string]any); record["message"] == "" {
		t.Fatalf("missing default message: %#v", out)
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "greynoise.lookup_ip", Input: map[string]any{"ip": "example.com"}})
	assertRuntimeCode(t, err, "invalid_input")
}

func TestCrtshExecutorNormalizesAndCapsCertificates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("match") != "ILIKE" || r.URL.Query().Get("output") != "json" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `[
			{"id":1,"issuer_ca_id":2,"issuer_name":"CA","common_name":"a.example.com","name_value":"a.example.com","not_before":"2026-01-01","not_after":"2027-01-01","serial_number":"01","extra":true},
			{"id":3,"common_name":"b.example.com"},
			{"id":4}
		]`)
	}))
	defer server.Close()

	executor := newCrtshExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "crtsh.search_certificates",
		Input:    map[string]any{"domain": "%.example.com", "limit": 2},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	result := out.(map[string]any)
	if result["returned"] != 2 || result["total_matches"] != 3 {
		t.Fatalf("counts = %#v", result)
	}
	first := result["certificates"].([]any)[0].(map[string]any)
	if first["issuer_name"] != "CA" || first["extra"] != true {
		t.Fatalf("first = %#v", first)
	}
	second := result["certificates"].([]any)[1].(map[string]any)
	if second["issuer_name"] != "" || second["id"] != 3 {
		t.Fatalf("second = %#v", second)
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "crtsh.search_certificates", Input: map[string]any{"domain": "https://example.com"}})
	assertRuntimeCode(t, err, "invalid_input")
}

func TestOSVExecutorQueryAndGet(t *testing.T) {
	var queryBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/query":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &queryBody)
			_, _ = io.WriteString(w, `{"vulns":[{"id":"GHSA-1"}],"next_page_token":"next"}`)
		case "/v1/vulns/GHSA-1":
			_, _ = io.WriteString(w, `{"id":"GHSA-1","summary":"issue"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	}))
	defer server.Close()

	executor := newOSVExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "osv.query_vulnerabilities",
		Input:    map[string]any{"ecosystem": "Go", "package": "example.com/mod", "version": "v1.0.0"},
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if out.(map[string]any)["nextPageToken"] != "next" {
		t.Fatalf("query out = %#v", out)
	}
	pkg := queryBody["package"].(map[string]any)
	if pkg["ecosystem"] != "Go" || queryBody["version"] != "v1.0.0" {
		t.Fatalf("query body = %#v", queryBody)
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "osv.get_vulnerability", Input: map[string]any{"id": "GHSA-1"}})
	if err != nil || out.(map[string]any)["summary"] != "issue" {
		t.Fatalf("get: %#v %v", out, err)
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "osv.get_vulnerability", Input: map[string]any{"id": "missing"}})
	assertRuntimeCode(t, err, "provider_error")
}

func TestITunesSearchExecutorSearchAndLookup(t *testing.T) {
	var queries []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		if r.URL.Path == "/lookup" && r.URL.Query().Get("id") == "broken" {
			_, _ = io.WriteString(w, `{"resultCount":0}`)
			return
		}
		_, _ = io.WriteString(w, `{"resultCount":2,"results":[{"id":1},{"id":2}]}`)
	}))
	defer server.Close()

	executor := newITunesSearchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "itunes_search.search_store",
		Input:    map[string]any{"term": "owl", "limit": 5, "explicit": false},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if out.(map[string]any)["returnedCount"] != 2 || queries[0].Get("explicit") != "No" || queries[0].Get("limit") != "5" {
		t.Fatalf("search out=%#v query=%v", out, queries[0])
	}

	if _, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "itunes_search.lookup_store",
		Input:    map[string]any{"bundleId": []any{"com.a", "com.b"}, "entity": "software"},
	}); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if queries[1].Get("bundleId") != "com.a,com.b" || queries[1].Get("entity") != "software" {
		t.Fatalf("lookup query = %v", queries[1])
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "itunes_search.lookup_store",
		Input:    map[string]any{"id": "1", "upc": "2"},
	})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "itunes_search.lookup_store", Input: map[string]any{"id": "broken"}})
	assertRuntimeCode(t, err, "provider_error")
}

func TestAllRatesTodayExecutorLatestAndConvert(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/USD":
			_, _ = io.WriteString(w, `{"result":"success","base_code":"USD","date":"2026-12-20","rates":{"EUR":0.9,"JPY":150},"attribution":"ECB"}`)
		case "/latest/XXX":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"result":"error","error-type":"unsupported-code","message":"unsupported code XXX"}`)
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	executor := newAllRatesTodayExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "allratestoday.get_latest_rates",
		Input:    map[string]any{"symbols": []any{"EUR"}},
	})
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	rates := out.(map[string]any)["rates"].(map[string]any)
	if len(rates) != 1 || rates["EUR"] != 0.9 {
		t.Fatalf("rates = %#v", rates)
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "allratestoday.convert",
		Input:    map[string]any{"from": "usd", "to": "JPY", "amount": float64(2)},
	})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if converted := out.(map[string]any); converted["rate"] != 150.0 || converted["result"] != 300.0 {
		t.Fatalf("converted = %#v", converted)
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "allratestoday.get_latest_rates",
		Input:    map[string]any{"symbols": []any{"GBP"}},
	})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "allratestoday.get_latest_rates",
		Input:    map[string]any{"base": "XXX"},
	})
	assertRuntimeCode(t, err, "invalid_input")
}

func TestWhoGhoExecutorBuildsODataQuery(t *testing.T) {
	var queries []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		_, _ = io.WriteString(w, `{"value":[{"code":"A"},{"code":"B"}]}`)
	}))
	defer server.Close()

	executor := newWhoGhoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "who_gho.list_dimension_values",
		Input:    map[string]any{"dimensionCode": "COUNTRY", "top": 10},
	})
	if err != nil {
		t.Fatalf("dimension values: %v", err)
	}
	if out.(map[string]any)["count"] != 2 || queries[0].Get("$top") != "10" {
		t.Fatalf("out=%#v query=%v", out, queries[0])
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "who_gho.get_indicator_data",
		Input: map[string]any{
			"indicatorCode": "WHOSIS_000001",
			"filters":       []any{map[string]any{"field": "SpatialDim", "operator": "eq", "value": "GLOBAL"}},
			"startYear":     2020,
			"endYear":       2021,
		},
	})
	if err != nil {
		t.Fatalf("indicator data: %v", err)
	}
	filter := queries[1].Get("$filter")
	if !strings.Contains(filter, "SpatialDim eq 'GLOBAL'") || !strings.Contains(filter, "TimeDim ge 2020") || !strings.Contains(filter, "TimeDim le 2021") {
		t.Fatalf("filter = %q", filter)
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "who_gho.get_indicator_data",
		Input:    map[string]any{"indicatorCode": "A", "startYear": 2022, "endYear": 2021},
	})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "who_gho.list_dimension_values",
		Input:    map[string]any{"dimensionCode": "A B"},
	})
	assertRuntimeCode(t, err, "invalid_input")
}

func TestWttrInExecutorNormalizesPayload(t *testing.T) {
	var query url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{
			"current_condition":[{"observation_time":"10:00","weatherDesc":[{"value":"Sunny "}],"weatherCode":"113","temp_C":"20","FeelsLikeC":"19","humidity":"50","weatherIconUrl":[{"value":"https://icon"}]}],
			"nearest_area":[{"areaName":[{"value":"Taipei"}],"region":[{"value":"Taipei"}],"country":[{"value":"Taiwan"}],"latitude":"25.0","longitude":"121.5"}],
			"request":[{"query":"Taipei","type":"City"}],
			"weather":[{"date":"2026-12-20","mintempC":"10","uvIndex":"3","astronomy":[{"sunrise":"06:00","moon_phase":"Waxing","moon_illumination":"80"}]}]
		}`)
	}))
	defer server.Close()

	executor := newWttrInExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "wttr_in.get_weather",
		Input:    map[string]any{"location": "Taipei, Taiwan", "units": "metric"},
	})
	if err != nil {
		t.Fatalf("weather: %v", err)
	}
	record := out.(map[string]any)
	current := record["current"].(map[string]any)
	location := record["location"].(map[string]any)
	forecast := record["forecast"].([]any)[0].(map[string]any)
	if current["temperatureC"] != 20.0 || current["description"] != "Sunny" {
		t.Fatalf("current = %#v", current)
	}
	if location["name"] != "Taipei" || location["latitude"] != 25.0 {
		t.Fatalf("location = %#v", location)
	}
	if astronomy := forecast["astronomy"].(map[string]any); astronomy["sunrise"] != "06:00" || astronomy["moonPhase"] != "Waxing" {
		t.Fatalf("astronomy = %#v", astronomy)
	}
	if query.Get("format") != "j1" || !query.Has("m") {
		t.Fatalf("query = %v", query)
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"nearest_area":[]}`)
	})
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "wttr_in.get_weather"})
	assertRuntimeCode(t, err, "provider_error")
}

func TestQuickChartShortURLUsesChartCreate(t *testing.T) {
	status := http.StatusOK
	body := `{"success":true,"url":"https://quickchart.io/chart/abc"}`
	var request map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chart/create" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := QuickChartExecutor{Client: server.Client(), BaseURL: server.URL}

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "quickchart.create_chart_short_url",
		Input:    map[string]any{"chart": map[string]any{"type": "bar"}, "width": float64(300), "key": "secret"},
	})
	if err != nil {
		t.Fatalf("short url: %v", err)
	}
	if record := out.(map[string]any); record["success"] != true || record["url"] != "https://quickchart.io/chart/abc" {
		t.Fatalf("out = %#v", out)
	}
	if request["width"] != 300.0 || request["key"] != "secret" {
		t.Fatalf("request = %#v", request)
	}

	status, body = http.StatusUnprocessableEntity, `{"message":"chart is invalid"}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "quickchart.create_chart_short_url",
		Input:    map[string]any{"chart": map[string]any{"type": "bar"}},
	})
	assertRuntimeCode(t, err, "invalid_input")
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

func TestArxivExecutorQueriesAndParsesAtom(t *testing.T) {
	var lastQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/query" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, arxivAtomFeed)
	}))
	defer server.Close()

	executor := newArxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: action, Input: input})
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
	if lastQuery.Get("search_query") != "all:graphene" || lastQuery.Get("start") != "0" || lastQuery.Get("max_results") != "10" {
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
	if authors, _ := first["authors"].([]string); strings.Join(authors, ",") != "Ada Lovelace,Alan Turing" {
		t.Fatalf("authors = %#v", first["authors"])
	}
	if categories, _ := first["categories"].([]string); strings.Join(categories, ",") != "cs.AI,cs.LG" {
		t.Fatalf("categories = %#v", first["categories"])
	}
	if first["primaryCategory"] != "cs.AI" || first["abstractUrl"] != "http://arxiv.org/abs/2301.00001v2" ||
		first["pdfUrl"] != "http://arxiv.org/pdf/2301.00001v2" || first["doi"] != "10.1000/xyz" ||
		first["journalRef"] != "J. Test 1" || first["comment"] != "3 pages" {
		t.Fatalf("paper links = %#v", first)
	}
	second, _ := papers[1].(map[string]any)
	if second["version"] != nil || second["baseId"] != "2302.00002" || second["pdfUrl"] != nil || second["doi"] != nil {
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
	execute("arxiv.search_by_all_fields", map[string]any{"query": "foo", "category": "cs.AI", "sortBy": "relevance"})
	if lastQuery.Get("search_query") != "all:foo AND cat:cs.AI" || lastQuery.Get("sortBy") != "relevance" {
		t.Fatalf("all fields query = %v", lastQuery)
	}

	single := execute("arxiv.get_paper", map[string]any{"id": "2301.00001"})
	if lastQuery.Get("id_list") != "2301.00001" || lastQuery.Get("max_results") != "1" || single["found"] != true {
		t.Fatalf("get paper = %v %#v", lastQuery, single)
	}
	if paper, _ := single["paper"].(map[string]any); paper["id"] != "2301.00001v2" {
		t.Fatalf("get paper = %#v", single)
	}

	execute("arxiv.get_papers", map[string]any{"ids": []any{"2301.00001", "2302.00002"}})
	if lastQuery.Get("id_list") != "2301.00001,2302.00002" || lastQuery.Get("max_results") != "2" {
		t.Fatalf("get papers = %v", lastQuery)
	}

	execute("arxiv.list_recent_papers", map[string]any{"category": "cs.AI", "start": float64(5), "maxResults": float64(3)})
	if lastQuery.Get("search_query") != "cat:cs.AI" || lastQuery.Get("sortBy") != "submittedDate" ||
		lastQuery.Get("sortOrder") != "descending" || lastQuery.Get("start") != "5" || lastQuery.Get("max_results") != "3" {
		t.Fatalf("recent query = %v", lastQuery)
	}

	if _, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "arxiv.unknown"}); err != nil {
		assertRuntimeCode(t, err, "action_not_found")
	}
}

func TestArxivExecutorMapsErrors(t *testing.T) {
	status, body := http.StatusOK, arxivAtomFeed
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newArxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	call := func(action string, input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: action, Input: input})
		return err
	}

	assertRuntimeCode(t, call("arxiv.search_papers", map[string]any{}), "invalid_input")
	assertRuntimeCode(t, call("arxiv.search_papers", map[string]any{"query": "x", "start": float64(-1)}), "invalid_input")
	assertRuntimeCode(t, call("arxiv.search_papers", map[string]any{"query": "x", "maxResults": float64(101)}), "invalid_input")
	assertRuntimeCode(t, call("arxiv.get_papers", map[string]any{"ids": []any{}}), "invalid_input")
	assertRuntimeCode(t, call("arxiv.search_by_all_fields", map[string]any{}), "invalid_input")

	status, body = http.StatusTooManyRequests, "slow down"
	assertRuntimeCode(t, call("arxiv.search_papers", map[string]any{"query": "x"}), "rate_limited")

	status, body = http.StatusInternalServerError, "boom"
	assertRuntimeCode(t, call("arxiv.search_papers", map[string]any{"query": "x"}), "provider_error")

	status, body = http.StatusUnauthorized, "no"
	err := call("arxiv.search_papers", map[string]any{"query": "x"})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("status = %v, want 502", err)
	}

	status, body = http.StatusOK, "not an atom feed"
	assertRuntimeCode(t, call("arxiv.search_papers", map[string]any{"query": "x"}), "provider_error")
}

const linuxDoTopicRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:discourse="http://www.discourse.org/" xmlns:content="http://purl.org/rss/1.0/modules/content/">
  <channel>
    <title>Latest topics</title>
    <link>https://linux.do/latest</link>
    <description>Latest topics on Linux DO</description>
    <item>
      <title>Hello Topic</title>
      <link>https://linux.do/t/hello-topic/123</link>
      <guid isPermaLink="false">https://linux.do/t/topic-123</guid>
      <dc:creator>alice</dc:creator>
      <category>Develop</category>
      <description><![CDATA[<p>First post &amp; more</p>]]></description>
      <content:encoded><![CDATA[<p>First post content</p>]]></content:encoded>
      <pubDate>Mon, 02 Jan 2024 03:04:05 +0000</pubDate>
      <discourse:topicPinned>Yes</discourse:topicPinned>
      <discourse:topicClosed>No</discourse:topicClosed>
    </item>
    <item>
      <title>Second Topic</title>
      <link>https://linux.do/t/second-topic/124</link>
      <guid>https://linux.do/t/topic-124</guid>
      <dc:creator>bob</dc:creator>
      <description><![CDATA[<p>Second</p>]]></description>
      <pubDate>not a date</pubDate>
      <discourse:topicArchived>true</discourse:topicArchived>
    </item>
    <item>
      <title>Third Topic</title>
      <link>https://linux.do/t/third-topic/125</link>
    </item>
  </channel>
</rss>`

const linuxDoPostRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <channel>
    <title>Latest posts</title>
    <link>https://linux.do/posts</link>
    <item>
      <title>Re: Hello Topic</title>
      <link>https://linux.do/t/hello-topic/123/2</link>
      <guid>https://linux.do/t/hello-topic/123/post-456-2</guid>
      <dc:creator>bob</dc:creator>
      <description><![CDATA[<p>reply</p>]]></description>
      <pubDate>Mon, 02 Jan 2024 03:04:05 +0000</pubDate>
    </item>
    <item>
      <title>Another post</title>
      <link>https://linux.do/t/other-topic/9#post_3</link>
      <guid>https://linux.do/t/other-topic/9/post-777</guid>
    </item>
  </channel>
</rss>`

const linuxDoBadgeRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:discourse="http://www.discourse.org/">
  <channel>
    <title>Badge grants</title>
    <item>
      <title>Bob Smith</title>
      <guid>https://linux.do/badges/7/grant?username=bob%20smith</guid>
      <discourse:grantedAt>2024-02-03</discourse:grantedAt>
      <discourse:grantedBy>admin</discourse:grantedBy>
    </item>
  </channel>
</rss>`

func TestLinuxDoExecutorParsesFeeds(t *testing.T) {
	var lastPath string
	var lastQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.EscapedPath(), r.URL.Query()
		path := lastPath
		switch {
		case path == "/posts.rss", strings.HasSuffix(path, "/posts.rss"), strings.HasSuffix(path, "/mentions.rss"),
			path == "/u/alice/activity.rss", strings.HasPrefix(path, "/t/topic/"):
			_, _ = io.WriteString(w, linuxDoPostRSS)
		case strings.Contains(path, "/badges/"):
			_, _ = io.WriteString(w, linuxDoBadgeRSS)
		default:
			_, _ = io.WriteString(w, linuxDoTopicRSS)
		}
	}))
	defer server.Close()

	executor := newLinuxDoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: action, Input: input})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		return result
	}

	topics := execute("linux_do.list_latest_topics", map[string]any{"limit": float64(2)})
	if lastPath != "/latest.rss" || topics["count"] != 2 {
		t.Fatalf("latest = %s %#v", lastPath, topics)
	}
	feed, _ := topics["feed"].(map[string]any)
	if feed["title"] != "Latest topics" || feed["link"] != "https://linux.do/latest" || feed["description"] != "Latest topics on Linux DO" {
		t.Fatalf("feed = %#v", feed)
	}
	list, _ := topics["topics"].([]any)
	first, _ := list[0].(map[string]any)
	if first["id"] != 123 || first["title"] != "Hello Topic" || first["url"] != "https://linux.do/t/hello-topic/123" ||
		first["author"] != "alice" || first["category"] != "Develop" || first["excerpt"] != "First post content" ||
		first["descriptionHtml"] != "<p>First post content</p>" || first["pubDate"] != "2024-01-02T03:04:05Z" ||
		first["pinned"] != true || first["closed"] != false || first["archived"] != nil {
		t.Fatalf("first topic = %#v", first)
	}
	if raw, _ := first["raw"].(map[string]any); raw["creator"] != "alice" || raw["topicPinned"] != "Yes" {
		t.Fatalf("raw = %#v", first["raw"])
	}
	second, _ := list[1].(map[string]any)
	if second["id"] != 124 || second["archived"] != true || second["pubDate"] != nil || second["excerpt"] != "Second" {
		t.Fatalf("second topic = %#v", second)
	}

	execute("linux_do.list_top_topics", map[string]any{"period": "weekly"})
	if lastPath != "/top.rss" || lastQuery.Get("period") != "weekly" {
		t.Fatalf("top = %s %v", lastPath, lastQuery)
	}
	execute("linux_do.list_hot_topics", nil)
	if lastPath != "/hot.rss" {
		t.Fatalf("hot = %s", lastPath)
	}
	execute("linux_do.list_category_topics", map[string]any{"slug": "develop", "id": float64(5)})
	if lastPath != "/c/develop/5.rss" {
		t.Fatalf("category = %s", lastPath)
	}
	execute("linux_do.list_tag_topics", map[string]any{"tag": "chatgpt"})
	if lastPath != "/tag/chatgpt.rss" {
		t.Fatalf("tag = %s", lastPath)
	}
	execute("linux_do.list_user_topics", map[string]any{"username": "some user"})
	if lastPath != "/u/some%20user/activity/topics.rss" {
		t.Fatalf("user topics = %s", lastPath)
	}
	execute("linux_do.list_category_tag_topics", map[string]any{"categorySlug": "develop", "categoryId": float64(5), "tag": "chatgpt"})
	if lastPath != "/tags/c/develop/5/chatgpt.rss" {
		t.Fatalf("category tag = %s", lastPath)
	}

	posts := execute("linux_do.list_latest_posts", map[string]any{"limit": float64(1)})
	if lastPath != "/posts.rss" || posts["count"] != 1 {
		t.Fatalf("posts = %s %#v", lastPath, posts)
	}
	postList, _ := posts["posts"].([]any)
	post, _ := postList[0].(map[string]any)
	if post["id"] != nil || post["topicId"] != 123 || post["postNumber"] != 2 || post["author"] != "bob" ||
		post["excerpt"] != "reply" || post["contentHtml"] != "<p>reply</p>" || post["pubDate"] != "2024-01-02T03:04:05Z" {
		t.Fatalf("post = %#v", post)
	}

	allPosts := execute("linux_do.list_latest_posts", nil)
	postList, _ = allPosts["posts"].([]any)
	secondPost, _ := postList[1].(map[string]any)
	if secondPost["id"] != 777 || secondPost["topicId"] != 9 || secondPost["postNumber"] != 3 {
		t.Fatalf("second post = %#v", secondPost)
	}

	execute("linux_do.list_topic_posts", map[string]any{"topicId": float64(123)})
	if lastPath != "/t/topic/123.rss" {
		t.Fatalf("topic posts = %s", lastPath)
	}
	execute("linux_do.list_topic_posts", map[string]any{"topicId": float64(123), "slug": "hello-topic"})
	if lastPath != "/t/hello-topic/123.rss" {
		t.Fatalf("topic posts slug = %s", lastPath)
	}
	execute("linux_do.list_user_posts", map[string]any{"username": "alice"})
	if lastPath != "/u/alice/activity.rss" {
		t.Fatalf("user posts = %s", lastPath)
	}
	execute("linux_do.list_group_posts", map[string]any{"name": "mods"})
	if lastPath != "/g/mods/posts.rss" {
		t.Fatalf("group posts = %s", lastPath)
	}
	execute("linux_do.list_group_mentions", map[string]any{"name": "mods"})
	if lastPath != "/g/mods/mentions.rss" {
		t.Fatalf("group mentions = %s", lastPath)
	}

	badges := execute("linux_do.list_badge_grants", map[string]any{"id": float64(7)})
	if lastPath != "/badges/7.rss" || badges["count"] != 1 {
		t.Fatalf("badges = %s %#v", lastPath, badges)
	}
	grants, _ := badges["grants"].([]any)
	grant, _ := grants[0].(map[string]any)
	if grant["grantee"] != "Bob Smith" || grant["username"] != "bob smith" || grant["grantedAt"] != "2024-02-03" ||
		grant["grantedBy"] != "admin" || grant["url"] != "https://linux.do/badges/7/grant?username=bob%20smith" {
		t.Fatalf("grant = %#v", grant)
	}

	if _, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "linux_do.unknown"}); err != nil {
		assertRuntimeCode(t, err, "action_not_found")
	}
}

func TestLinuxDoExecutorMapsErrors(t *testing.T) {
	status, body := http.StatusOK, linuxDoTopicRSS
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newLinuxDoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	call := func(action string, input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: action, Input: input})
		return err
	}

	assertRuntimeCode(t, call("linux_do.list_category_topics", map[string]any{"id": float64(5)}), "invalid_input")
	assertRuntimeCode(t, call("linux_do.list_category_topics", map[string]any{"slug": "develop", "id": float64(0)}), "invalid_input")
	assertRuntimeCode(t, call("linux_do.list_latest_topics", map[string]any{"limit": float64(0)}), "invalid_input")
	assertRuntimeCode(t, call("linux_do.list_latest_topics", map[string]any{"limit": float64(101)}), "invalid_input")

	status, body = http.StatusNotFound, "missing"
	err := call("linux_do.list_tag_topics", map[string]any{"tag": "chatgpt"})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusNotFound {
		t.Fatalf("status = %v, want 404", err)
	}

	status, body = http.StatusTooManyRequests, "later"
	assertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "rate_limited")

	status, body = http.StatusInternalServerError, "boom"
	assertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")

	status, body = http.StatusForbidden, "blocked"
	err = call("linux_do.list_latest_topics", nil)
	assertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("status = %v, want 502", err)
	}

	status, body = http.StatusOK, "Just a moment..."
	assertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")

	status, body = http.StatusOK, "<html>not rss</html>"
	assertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")

	status, body = http.StatusOK, "<?xml version=\"1.0\"?><rss><channel><item></channel></rss>"
	assertRuntimeCode(t, call("linux_do.list_latest_topics", nil), "provider_error")
}
