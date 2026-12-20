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
	"time"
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

func TestLacunaExecutorSearchAndValidation(t *testing.T) {
	var query url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"query":"graph nets","type_filter":"paper","total_results":1,"results":[{"type":"paper","id":"art_1","score":1.5,"url":"/paper/art_1"}]}`)
	}))
	defer server.Close()

	executor := newLacunaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.sleep = func(context.Context, time.Duration) error { return nil }

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "lacuna.search",
		Input: map[string]any{
			"query":          " graph nets ",
			"searchType":     "papers",
			"limit":          5,
			"offset":         2,
			"dateFrom":       "2020-02",
			"dateTo":         "2020-03-01",
			"venue":          "NeurIPS",
			"sort":           "year_desc",
			"rankingProfile": "bm25",
			"fields":         "title^2",
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for name, want := range map[string]string{
		"q": "graph nets", "type": "paper", "limit": "5", "offset": "2",
		"sort": "year_desc", "ranking_profile": "bm25_title_abstract",
		"date_from": "2020-02", "date_to": "2020-03-01", "venue": "NeurIPS", "fields": "title^2",
	} {
		if got := query.Get(name); got != want {
			t.Fatalf("query %s = %q, want %q (all: %v)", name, got, want, query)
		}
	}
	results := out.(map[string]any)["results"].([]any)
	if item := results[0].(map[string]any); item["url"] != server.URL+"/paper/art_1" {
		t.Fatalf("result = %#v", item)
	}

	for name, input := range map[string]map[string]any{
		"missing query":       {},
		"unknown search type": {"query": "x", "searchType": "misplaced"},
		"limit out of range":  {"query": "x", "limit": 51},
		"offset below zero":   {"query": "x", "offset": -1},
		"bad date":            {"query": "x", "dateFrom": "2020-13"},
		"reversed date range": {"query": "x", "dateFrom": "2021", "dateTo": "2020"},
		"semantic with fields": {
			"query": "x", "rankingProfile": "semantic", "fields": "title",
		},
		"semantic with sort": {
			"query": "x", "rankingProfile": "semantic", "sort": "year_asc",
		},
		"bm25 on authors": {
			"query": "x", "searchType": "author", "rankingProfile": "bm25",
		},
		"unknown field": {
			"query": "x", "fields": "bogus",
		},
		"field absent from type": {
			"query": "x", "searchType": "author", "fields": "abstract",
		},
		"field weight out of range": {
			"query": "x", "fields": "title^101",
		},
	} {
		if _, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "lacuna.search", Input: input}); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else {
			assertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestLacunaExecutorRoutesEveryAction(t *testing.T) {
	type recorded struct {
		path  string
		query url.Values
	}
	var requests []recorded
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, recorded{path: r.URL.Path, query: r.URL.Query()})
		if strings.HasPrefix(r.URL.Path, "/api/v1/context/paper/") {
			_, _ = io.WriteString(w, `{"type":"paper","id":"art_ABC-1","url":"/paper/art_ABC-1","summary_markdown":"read /paper/art_ABC-1. but not https://arxiv.org/pdf/1234"}`)
			return
		}
		_, _ = io.WriteString(w, `{"type":"entity","id":"x","url":"/cluster/x"}`)
	}))
	defer server.Close()

	executor := newLacunaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.sleep = func(context.Context, time.Duration) error { return nil }
	ctx := context.Background()
	last := func() recorded { return requests[len(requests)-1] }

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_paper", Input: map[string]any{
		"paperIdOrUrl": server.URL + "/paper/example/art_ABC-1",
		"figureLimit":  3,
	}})
	if err != nil {
		t.Fatalf("get_paper: %v", err)
	}
	paper := out.(map[string]any)
	if paper["artifact_id"] != "art_ABC-1" {
		t.Fatalf("paper = %#v", paper)
	}
	if paper["url"] != server.URL+"/paper/art_ABC-1" {
		t.Fatalf("url = %#v", paper["url"])
	}
	if paper["summary_markdown"] != "read "+server.URL+"/paper/art_ABC-1. but not https://arxiv.org/pdf/1234" {
		t.Fatalf("markdown = %#v", paper["summary_markdown"])
	}
	if req := last(); req.path != "/api/v1/context/paper/art_ABC-1" || req.query.Get("view") != "compact" || req.query.Get("figure_limit") != "3" {
		t.Fatalf("paper request = %+v", req)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_paper", Input: map[string]any{
		"paperIdOrUrl": "art_ABC-1", "view": "full",
	}}); err != nil {
		t.Fatalf("get_paper full: %v", err)
	}
	if req := last(); req.path != "/api/v1/papers/art_ABC-1" || len(req.query) != 0 {
		t.Fatalf("paper full request = %+v", req)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_paper", Input: map[string]any{
		"paperIdOrUrl": "art_ABC-1", "view": "figures",
	}}); err != nil {
		t.Fatalf("get_paper figures: %v", err)
	}
	if req := last(); req.path != "/api/v1/papers/art_ABC-1/figures" {
		t.Fatalf("paper figures request = %+v", req)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_direction", Input: map[string]any{
		"directionIdOrUrl": server.URL + "/direction/example/91", "view": "full",
	}})
	if err != nil {
		t.Fatalf("get_direction: %v", err)
	}
	if out.(map[string]any)["cluster_id"] != 91 {
		t.Fatalf("direction = %#v", out)
	}
	if req := last(); req.path != "/api/v1/clusters/91" || len(req.query) != 0 {
		t.Fatalf("direction request = %+v", req)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_direction", Input: map[string]any{
		"directionIdOrUrl": 91,
	}}); err != nil {
		t.Fatalf("get_direction context: %v", err)
	}
	if req := last(); req.path != "/api/v1/context/direction/91" || req.query.Get("view") != "compact" {
		t.Fatalf("direction context request = %+v", req)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_direction_papers", Input: map[string]any{
		"directionIdOrUrl": server.URL + "/cluster/example-91/md", "page": 2, "limit": 50, "view": "full",
	}}); err != nil {
		t.Fatalf("get_direction_papers: %v", err)
	}
	if req := last(); req.path != "/api/v1/clusters/91/papers" || req.query.Get("page") != "2" || req.query.Get("limit") != "50" || req.query.Get("view") != "complete" {
		t.Fatalf("direction papers request = %+v", req)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_author_context", Input: map[string]any{
		"authorIdOrUrl": server.URL + "/author/example/aut_example", "view": "full", "includeNeighbors": true,
	}})
	if err != nil {
		t.Fatalf("get_author_context: %v", err)
	}
	if out.(map[string]any)["author_id"] != "aut_example" {
		t.Fatalf("author = %#v", out)
	}
	if req := last(); req.path != "/api/v1/context/author/aut_example" || req.query.Get("include_neighbors") != "true" || req.query.Has("view") {
		t.Fatalf("author request = %+v", req)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.get_hypothesis", Input: map[string]any{
		"hypothesisIdOrUrl": server.URL + "/hypothesis/slug-DB4199B6B8055F3E/md", "view": "full",
	}})
	if err != nil {
		t.Fatalf("get_hypothesis: %v", err)
	}
	if out.(map[string]any)["hypothesis_id"] != "db4199b6b8055f3e" {
		t.Fatalf("hypothesis = %#v", out)
	}
	if req := last(); req.path != "/api/v1/hypotheses/db4199b6b8055f3e" {
		t.Fatalf("hypothesis request = %+v", req)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "lacuna.unknown"}); err == nil {
		t.Fatal("unknown action: expected an error")
	} else {
		assertRuntimeCode(t, err, "action_not_found")
	}

	for name, request := range map[string]ExecuteRequest{
		"foreign origin": {ActionID: "lacuna.get_paper", Input: map[string]any{"paperIdOrUrl": "https://example.com/paper/art_1"}},
		"missing id":     {ActionID: "lacuna.get_paper", Input: map[string]any{"paperIdOrUrl": server.URL + "/paper/example"}},
		"bad view":       {ActionID: "lacuna.get_hypothesis", Input: map[string]any{"hypothesisIdOrUrl": "db4199b6b8055f3e", "view": "bogus"}},
		"dotdot author":  {ActionID: "lacuna.get_author_context", Input: map[string]any{"authorIdOrUrl": ".."}},
	} {
		if _, err := executor.Execute(ctx, request); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else {
			assertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestLacunaExecutorRetriesAndMapsErrors(t *testing.T) {
	type reply struct {
		status     int
		retryAfter string
		body       string
	}
	replies := []reply{
		{status: http.StatusTooManyRequests, retryAfter: "0", body: `{"detail":"slow down"}`},
		{status: http.StatusBadGateway, body: `gateway`},
		{status: http.StatusOK, body: `{"value":1}`},
	}
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reply := replies[min(attempts, len(replies)-1)]
		attempts++
		if reply.retryAfter != "" {
			w.Header().Set("Retry-After", reply.retryAfter)
		}
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	defer server.Close()

	executor := newLacunaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	var delays []time.Duration
	executor.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}

	out, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "lacuna.get_direction", Input: map[string]any{"directionIdOrUrl": 91}})
	if err != nil {
		t.Fatalf("retried request: %v", err)
	}
	if attempts != 3 || len(delays) != 2 || delays[0] != 0 || delays[1] != time.Second {
		t.Fatalf("attempts = %d, delays = %v", attempts, delays)
	}
	if out.(map[string]any)["value"] != 1.0 {
		t.Fatalf("out = %#v", out)
	}

	execute := func() error {
		_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "lacuna.get_direction", Input: map[string]any{"directionIdOrUrl": 91}})
		return err
	}

	replies = []reply{{status: http.StatusInternalServerError, body: `{"detail":"boom"}`}}
	attempts = 0
	err = execute()
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway || runtimeError.Message != "boom" {
		t.Fatalf("500 error = %v", err)
	}
	if attempts != 1 {
		t.Fatalf("500 attempts = %d", attempts)
	}

	replies = []reply{{status: http.StatusUnauthorized, body: `{"message":"unauthorized"}`}}
	attempts = 0
	err = execute()
	assertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusUnauthorized || runtimeError.Message != "unauthorized" {
		t.Fatalf("401 error = %v", err)
	}
	if attempts != 1 {
		t.Fatalf("401 attempts = %d", attempts)
	}

	replies = []reply{{status: http.StatusTooManyRequests, retryAfter: "1", body: `{"detail":"slow"}`}}
	err = execute()
	assertRuntimeCode(t, err, "rate_limited")

	replies = []reply{{status: http.StatusBadGateway, body: `<html>bad gateway</html>`}}
	err = execute()
	assertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Message != "<html>bad gateway</html>" {
		t.Fatalf("gateway error = %v", err)
	}

	for name, body := range map[string]string{"non-object": `[]`, "empty": ``} {
		replies = []reply{{status: http.StatusOK, body: body}}
		if err := execute(); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else {
			assertRuntimeCode(t, err, "provider_error")
		}
	}
}

func TestOpenfdaExecutorSearchAndCount(t *testing.T) {
	var paths []string
	var queries []url.Values
	body := `{"meta":{"disclaimer":"Informational","terms":"https://terms","license":"https://license","last_updated":"2024-01-02","results":{"skip":1,"limit":2,"total":10}},"results":[{"id":"a"},{"id":"b"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.Query())
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newOpenfdaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID:    "openfda.search_drug_records",
		Credentials: `{"apiKey":"secret"}`,
		Input: map[string]any{
			"dataset": "event",
			"search":  "openfda.brand_name:Advil",
			"sort":    "receivedate:desc",
			"limit":   2,
			"skip":    1,
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	record := out.(map[string]any)
	meta := record["meta"].(map[string]any)
	if meta["lastUpdated"] != "2024-01-02" || meta["skip"] != 1 || meta["limit"] != 2 || meta["total"] != 10 {
		t.Fatalf("meta = %#v", meta)
	}
	if meta["disclaimer"] != "Informational" || meta["terms"] != "https://terms" || meta["license"] != "https://license" {
		t.Fatalf("meta = %#v", meta)
	}
	if raw, ok := meta["raw"].(map[string]any); !ok || raw["last_updated"] != "2024-01-02" {
		t.Fatalf("meta raw = %#v", meta["raw"])
	}
	if records := record["records"].([]any); len(records) != 2 || records[0].(map[string]any)["id"] != "a" {
		t.Fatalf("records = %#v", record["records"])
	}
	if paths[0] != "/drug/event.json" {
		t.Fatalf("path = %s", paths[0])
	}
	query := queries[0]
	if query.Get("search") != "openfda.brand_name:Advil" || query.Get("sort") != "receivedate:desc" ||
		query.Get("limit") != "2" || query.Get("skip") != "1" || query.Get("api_key") != "secret" {
		t.Fatalf("query = %v", query)
	}

	body = `{"meta":{},"results":[{"term":"headache","count":7}]}`
	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "openfda.count_drug_values",
		Input: map[string]any{
			"dataset": "label",
			"field":   "patient.reaction.reactionmeddrapt.exact",
			"search":  "receivedate:[20240101 TO 20241231]",
			"limit":   5,
		},
	})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	counts := out.(map[string]any)["counts"].([]any)
	if len(counts) != 1 || counts[0].(map[string]any)["term"] != "headache" || counts[0].(map[string]any)["count"] != 7 {
		t.Fatalf("counts = %#v", counts)
	}
	meta = out.(map[string]any)["meta"].(map[string]any)
	if meta["disclaimer"] != nil || meta["lastUpdated"] != nil || meta["skip"] != nil || meta["total"] != nil {
		t.Fatalf("empty meta = %#v", meta)
	}
	query = queries[1]
	if query.Get("count") != "patient.reaction.reactionmeddrapt.exact" || query.Get("limit") != "5" || query.Get("api_key") != "" {
		t.Fatalf("query = %v", query)
	}
}

func TestOpenfdaExecutorErrors(t *testing.T) {
	status := http.StatusOK
	body := `{"error":{"message":"No matches found!"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newOpenfdaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	search := func(input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "openfda.search_drug_records", Input: input})
		return err
	}

	status, body = http.StatusTooManyRequests, `{"error":{"message":"Too many requests"}}`
	assertRuntimeCode(t, search(map[string]any{"dataset": "event"}), "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":{"message":"Invalid API key"}}`
	err := search(map[string]any{"dataset": "event"})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("401 mapped to %#v", err)
	}

	status, body = http.StatusNotFound, `{"error":{"message":"No matches found!"}}`
	err = search(map[string]any{"dataset": "event"})
	assertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadRequest {
		t.Fatalf("404 mapped to %#v", err)
	}

	status, body = http.StatusInternalServerError, `{"message":"upstream exploded"}`
	assertRuntimeCode(t, search(map[string]any{"dataset": "event"}), "provider_error")

	status, body = http.StatusOK, `{"results":{}}`
	assertRuntimeCode(t, search(map[string]any{"dataset": "event"}), "provider_error")

	status, body = http.StatusOK, `{"results":[{"term":"x","count":"many"}]}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "openfda.count_drug_values",
		Input:    map[string]any{"dataset": "event", "field": "term"},
	})
	assertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "openfda.unknown"})
	assertRuntimeCode(t, err, "action_not_found")
	assertRuntimeCode(t, search(map[string]any{"dataset": "unknown"}), "invalid_input")
	assertRuntimeCode(t, search(map[string]any{"dataset": "event", "limit": 100}), "invalid_input")
	assertRuntimeCode(t, search(map[string]any{"dataset": "event", "skip": -1}), "invalid_input")
	assertRuntimeCode(t, search(map[string]any{"dataset": "event", "skip": 25999, "limit": 99}), "invalid_input")

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID:    "openfda.search_drug_records",
		Credentials: `not-json`,
		Input:       map[string]any{"dataset": "event"},
	})
	assertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBiorxivMedrxivExecutorActions(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case strings.HasPrefix(r.URL.Path, "/details/biorxiv/10.1101/"):
			_, _ = io.WriteString(w, `{"messages":[{"status":"ok"}],"collection":[{"doi":"10.1101/339747","title":"One","date":"2024-01-01","version":"1"}]}`)
		case strings.HasPrefix(r.URL.Path, "/details/biorxiv/"):
			_, _ = io.WriteString(w, `{"messages":[{"status":"ok","cursor":0,"count":2,"total":5}],"collection":[{},{}]}`)
		case strings.HasPrefix(r.URL.Path, "/pub/"):
			_, _ = io.WriteString(w, `{"messages":[{"status":"ok","cursor":3,"count":"1","total":"9"}],"collection":[{"biorxiv_doi":"10.1101/1"}]}`)
		case strings.HasPrefix(r.URL.Path, "/publisher/"):
			_, _ = io.WriteString(w, `{"messages":[{"status":"no articles found"}],"collection":[]}`)
		case r.URL.Path == "/sum/m/json":
			_, _ = io.WriteString(w, `{"messages":[{"status":"ok"}],"sum":[{"month":"2024-01","count":2}]}`)
		case r.URL.Path == "/usage/y/medrxiv/json":
			_, _ = io.WriteString(w, `{"messages":[{"status":"ok"}],"usage":[{"year":"2024","count":3}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	executor := newBiorxivMedrxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.list_preprints",
		Input: map[string]any{
			"server":    "biorxiv",
			"startDate": "2024-01-01",
			"endDate":   "2024-01-31",
			"cursor":    2,
			"category":  "genomics",
		},
	})
	if err != nil {
		t.Fatalf("list preprints: %v", err)
	}
	page := out.(map[string]any)
	if page["cursor"] != 0 || page["count"] != 2 || page["total"] != 5 || len(page["preprints"].([]any)) != 2 {
		t.Fatalf("page = %#v", page)
	}
	if paths[0] != "/details/biorxiv/2024-01-01/2024-01-31/2/json?category=genomics" {
		t.Fatalf("path = %s", paths[0])
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_preprint",
		Input:    map[string]any{"server": "biorxiv", "doi": "10.1101/339747"},
	})
	if err != nil {
		t.Fatalf("get preprint: %v", err)
	}
	if out.(map[string]any)["found"] != true || len(out.(map[string]any)["preprints"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if paths[1] != "/details/biorxiv/10.1101/339747/na/json?" {
		t.Fatalf("path = %s", paths[1])
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.list_published_articles",
		Input:    map[string]any{"startDate": "2024-01-01", "endDate": "2024-01-31", "cursor": 4},
	})
	if err != nil {
		t.Fatalf("published: %v", err)
	}
	page = out.(map[string]any)
	if page["cursor"] != 3 || page["count"] != 1 || page["total"] != 9 || len(page["publications"].([]any)) != 1 {
		t.Fatalf("page = %#v", page)
	}
	if paths[2] != "/pub/2024-01-01/2024-01-31/4/json?" {
		t.Fatalf("path = %s", paths[2])
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.list_publisher_articles",
		Input:    map[string]any{"startDate": "2024-01-01", "endDate": "2024-01-31", "publisherPrefix": "10.15252"},
	})
	if err != nil {
		t.Fatalf("publisher: %v", err)
	}
	if len(out.(map[string]any)["publications"].([]any)) != 0 {
		t.Fatalf("out = %#v", out)
	}
	if paths[3] != "/publisher/10.15252/2024-01-01/2024-01-31/0?" {
		t.Fatalf("path = %s", paths[3])
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_content_statistics",
		Input:    map[string]any{"interval": "monthly"},
	})
	if err != nil {
		t.Fatalf("content statistics: %v", err)
	}
	if rows := out.(map[string]any)["statistics"].([]any); len(rows) != 1 || rows[0].(map[string]any)["month"] != "2024-01" {
		t.Fatalf("rows = %#v", out)
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_usage_statistics",
		Input:    map[string]any{"server": "medrxiv", "interval": "yearly"},
	})
	if err != nil {
		t.Fatalf("usage statistics: %v", err)
	}
	if rows := out.(map[string]any)["statistics"].([]any); len(rows) != 1 || rows[0].(map[string]any)["year"] != "2024" {
		t.Fatalf("rows = %#v", out)
	}
	if paths[5] != "/usage/y/medrxiv/json?" {
		t.Fatalf("path = %s", paths[5])
	}
}

func TestBiorxivMedrxivExecutorErrors(t *testing.T) {
	status := http.StatusOK
	body := `{"messages":[{"status":"ok"}],"collection":[]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newBiorxivMedrxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	list := func(input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "biorxiv_medrxiv.list_preprints", Input: input})
		return err
	}
	valid := map[string]any{"server": "biorxiv", "startDate": "2024-01-01", "endDate": "2024-01-31"}

	_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "biorxiv_medrxiv.unknown"})
	assertRuntimeCode(t, err, "action_not_found")
	assertRuntimeCode(t, list(map[string]any{"server": "arxiv", "startDate": "2024-01-01", "endDate": "2024-01-31"}), "invalid_input")
	assertRuntimeCode(t, list(map[string]any{"server": "biorxiv", "startDate": "..", "endDate": "2024-01-31"}), "invalid_input")
	assertRuntimeCode(t, list(map[string]any{"server": "biorxiv", "startDate": "2024-01-01", "endDate": "2024-01-31", "cursor": -1}), "invalid_input")
	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_preprint",
		Input:    map[string]any{"server": "biorxiv", "doi": "no-slash"},
	})
	assertRuntimeCode(t, err, "invalid_input")

	status, body = http.StatusTooManyRequests, `{"messages":[{"status":"error"}]}`
	assertRuntimeCode(t, list(valid), "rate_limited")

	status, body = http.StatusInternalServerError, `{"messages":[{"status":"error"}]}`
	assertRuntimeCode(t, list(valid), "provider_error")

	status, body = http.StatusOK, `{"messages":[{"status":"invalid date"}]}`
	err = list(valid)
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadRequest {
		t.Fatalf("message status mapped to %#v", err)
	}

	status, body = http.StatusOK, `{"messages":[{"status":"ok"}],"other":{}}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_content_statistics",
		Input:    map[string]any{"interval": "monthly"},
	})
	assertRuntimeCode(t, err, "provider_error")
}

func TestScanMalwareExecutorActionsAndErrorMapping(t *testing.T) {
	type scanMalwareCall struct {
		method string
		path   string
		query  url.Values
		body   map[string]any
	}
	var calls []scanMalwareCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		call := scanMalwareCall{method: r.Method, path: r.URL.Path, query: r.URL.Query()}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &call.body)
		}
		calls = append(calls, call)

		switch r.URL.Path {
		case "/api/v1/scan":
			_, _ = io.WriteString(w, `{"scan_id":"scan-1","status":"queued","message":"accepted","scan_type":"public","submitted_at":"2026-01-01T00:00:00Z"}`)
		case "/api/v1/scan/scan-1/summary":
			_, _ = io.WriteString(w, `{"scan_id":"scan-1","status":"completed","risk_score":12}`)
		case "/api/v1/search/smql":
			_, _ = io.WriteString(w, `{"query":"domain:example.com","results":[{"scan_id":"scan-2"}],"pagination":{"page":2,"limit":10}}`)
		case "/api/v1/domains/example.com/scans":
			_, _ = io.WriteString(w, `[{"scan_id":"scan-3","url":"https://example.com","matched_on":["url"],"title":"Example"}]`)
		case "/api/v1/ct/dns/example.com":
			_, _ = io.WriteString(w, `{"domain":"example.com","subdomains":["www.example.com"],"subdomain_count":1}`)
		case "/api/v1/scan/unauthorized/summary":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"no access"}}`)
		case "/api/v1/scan/timeout/summary":
			w.WriteHeader(http.StatusRequestTimeout)
		case "/api/v1/scan/limited/summary":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":"slow down"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := newScanMalwareExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{
		ActionID: "scanmalware.submit_scan",
		Input:    map[string]any{"url": "https://example.com", "visibility": "public"},
	})
	if err != nil {
		t.Fatalf("submit_scan: %v", err)
	}
	if record := out.(map[string]any); record["scan_id"] != "scan-1" {
		t.Fatalf("submit_scan out = %#v", out)
	}
	last := calls[len(calls)-1]
	if last.method != http.MethodPost || last.path != "/api/v1/scan" || last.body["url"] != "https://example.com" || last.body["scan_type"] != "public" {
		t.Fatalf("submit_scan call = %#v", last)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "scanmalware.get_scan_summary", Input: map[string]any{"scanId": "scan-1"}}); err != nil {
		t.Fatalf("get_scan_summary: %v", err)
	}
	if last = calls[len(calls)-1]; last.path != "/api/v1/scan/scan-1/summary" {
		t.Fatalf("get_scan_summary path = %s", last.path)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{
		ActionID: "scanmalware.search_scans",
		Input:    map[string]any{"query": "domain:example.com", "page": float64(2), "limit": float64(10), "sort": "newest"},
	}); err != nil {
		t.Fatalf("search_scans: %v", err)
	}
	last = calls[len(calls)-1]
	if last.query.Get("q") != "domain:example.com" || last.query.Get("page") != "2" || last.query.Get("limit") != "10" || last.query.Get("sort") != "newest" {
		t.Fatalf("search_scans query = %v", last.query)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID: "scanmalware.get_domain_scans",
		Input:    map[string]any{"domain": "example.com", "limit": float64(5), "status": "completed"},
	})
	if err != nil {
		t.Fatalf("get_domain_scans: %v", err)
	}
	scans := out.(map[string]any)["scans"].([]any)
	if len(scans) != 1 || scans[0].(map[string]any)["matched_on"].([]any)[0] != "url" {
		t.Fatalf("get_domain_scans out = %#v", out)
	}
	last = calls[len(calls)-1]
	if last.query.Get("limit") != "5" || last.query.Get("status") != "completed" {
		t.Fatalf("get_domain_scans query = %v", last.query)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{
		ActionID: "scanmalware.get_domain_dns",
		Input:    map[string]any{"domain": "example.com", "includeSubdomains": true, "subdomainLimit": float64(100)},
	}); err != nil {
		t.Fatalf("get_domain_dns: %v", err)
	}
	last = calls[len(calls)-1]
	if last.query.Get("include_subdomains") != "true" || last.query.Get("subdomain_limit") != "100" {
		t.Fatalf("get_domain_dns query = %v", last.query)
	}

	for _, domain := range []string{"../admin", "not a domain"} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "scanmalware.get_domain_scans", Input: map[string]any{"domain": domain}})
		assertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "scanmalware.submit_scan", Input: map[string]any{"url": "https://example.com"}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "scanmalware.missing", Input: map[string]any{}})
	assertRuntimeCode(t, err, "action_not_found")

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "scanmalware.get_scan_summary", Input: map[string]any{"scanId": "unauthorized"}})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway || !strings.Contains(runtimeError.Message, "no access") {
		t.Fatalf("401 error = %#v", err)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "scanmalware.get_scan_summary", Input: map[string]any{"scanId": "timeout"}})
	assertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusGatewayTimeout {
		t.Fatalf("408 error = %#v", err)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "scanmalware.get_scan_summary", Input: map[string]any{"scanId": "limited"}})
	assertRuntimeCode(t, err, "rate_limited")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusTooManyRequests || !strings.Contains(runtimeError.Message, "7") {
		t.Fatalf("429 error = %#v", err)
	}
}

func TestDataCiteExecutorJSONAPIAndAPIKey(t *testing.T) {
	type dataCiteCall struct {
		path          string
		escapedPath   string
		query         url.Values
		accept        string
		authorization string
	}
	var calls []dataCiteCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, dataCiteCall{
			path:          r.URL.Path,
			escapedPath:   r.URL.EscapedPath(),
			query:         r.URL.Query(),
			accept:        r.Header.Get("accept"),
			authorization: r.Header.Get("authorization"),
		})

		switch r.URL.Path {
		case "/dois/10.14454/qdd3-ps68":
			_, _ = io.WriteString(w, `{"data":{"id":"10.14454/qdd3-ps68","type":"dois","attributes":{"titles":[]}}}`)
		case "/dois":
			_, _ = io.WriteString(w, `{"data":[{"id":"10.14454/qdd3-ps68","type":"dois","attributes":{}}],"meta":{"total":1},"links":{"next":"cursor"}}`)
		case "/dois/unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"errors":[{"title":"Unauthorized","detail":"bad API key"}]}`)
		case "/dois/limited":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"errors":[{"title":"Too Many Requests"}]}`)
		case "/dois/malformed":
			_, _ = io.WriteString(w, `not json`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := newDataCiteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{
		ActionID: "datacite.get_doi",
		Input:    map[string]any{"doi": "https://doi.org/10.14454/qdd3-ps68", "affiliation": true},
	})
	if err != nil {
		t.Fatalf("get_doi: %v", err)
	}
	if out.(map[string]any)["data"].(map[string]any)["id"] != "10.14454/qdd3-ps68" {
		t.Fatalf("get_doi out = %#v", out)
	}
	last := calls[len(calls)-1]
	if last.escapedPath != "/dois/10.14454%2Fqdd3-ps68" || last.query.Get("affiliation") != "true" || last.query.Has("publisher") {
		t.Fatalf("get_doi call = %#v", last)
	}
	if last.accept != "application/vnd.api+json" || last.authorization != "" {
		t.Fatalf("get_doi headers = %#v", last)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID: "datacite.list_dois",
		Input: map[string]any{
			"query":           "titles.title:climate",
			"states":          []any{"draft", "findable"},
			"resourceTypeIds": []any{"dataset"},
			"hasCitations":    float64(3),
			"detail":          true,
			"pageSize":        float64(50),
			"pageCursor":      "cursor-1",
		},
	})
	if err != nil {
		t.Fatalf("list_dois: %v", err)
	}
	if out.(map[string]any)["meta"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("list_dois out = %#v", out)
	}
	last = calls[len(calls)-1]
	wantQuery := map[string]string{
		"query":            "titles.title:climate",
		"state":            "draft,findable",
		"resource-type-id": "dataset",
		"has-citations":    "3",
		"detail":           "true",
		"page[size]":       "50",
		"page[cursor]":     "cursor-1",
	}
	for name, want := range wantQuery {
		if got := last.query.Get(name); got != want {
			t.Fatalf("list_dois query[%s] = %q, want %q", name, got, want)
		}
	}

	_, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "datacite.get_doi",
		Input:       map[string]any{"doi": "10.14454/qdd3-ps68"},
		Credentials: `{"apiKey":"DC.secret"}`,
	})
	if err != nil {
		t.Fatalf("get_doi with api key: %v", err)
	}
	if got := calls[len(calls)-1].authorization; got != "Basic REMuc2VjcmV0Og==" {
		t.Fatalf("authorization = %q", got)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "  "}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "datacite.missing", Input: map[string]any{}})
	assertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "10.1/x"}, Credentials: "not json"})
	assertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "unauthorized"}})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway || !strings.Contains(runtimeError.Message, "bad API key") {
		t.Fatalf("401 error = %#v", err)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "limited"}})
	assertRuntimeCode(t, err, "rate_limited")

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "malformed"}})
	assertRuntimeCode(t, err, "provider_error")
}

func TestFundzwatchExecutorActions(t *testing.T) {
	var method, path, query, authorization string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query, authorization = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("authorization")
		body = nil
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		switch r.URL.Path {
		case "/v1/funded_hiring":
			_, _ = io.WriteString(w, `{"funded_hiring":[{"name":"a"}],"summary":{"count":1},"meta":{"tier":"free"},"attribution":{"source":"fundz"}}`)
		case "/v1/renewal_radar":
			_, _ = io.WriteString(w, `{"renewal_radar":[{"name":"b"}],"summary":{},"meta":{"attribution":{"license":"fundz"}}}`)
		case "/v1/stacked_borrowers":
			_, _ = io.WriteString(w, `{"stacked_borrowers":[],"summary":{},"meta":{}}`)
		case "/v1/benefit_plans":
			_, _ = io.WriteString(w, `{"benefit_plans":[],"summary":{},"meta":{}}`)
		case "/v1/money_in_motion":
			_, _ = io.WriteString(w, `{"money_in_motion":[],"summary":{},"meta":{}}`)
		case "/v1/lenders":
			_, _ = io.WriteString(w, `{"lenders":[{"name":"lender"}],"meta":{"page":1}}`)
		case "/v1/brokers":
			_, _ = io.WriteString(w, `{"brokers":[{"name":"broker"}],"meta":{}}`)
		case "/v1/watch/signals":
			_, _ = io.WriteString(w, `{"signals_found":1,"signals":[{"id":"s"}]}`)
		case "/v1/watch/events":
			_, _ = io.WriteString(w, `{"total":2,"events":[{"id":"e"}]}`)
		case "/v1/watch/market/pulse":
			_, _ = io.WriteString(w, `{"pulse":{"index":1}}`)
		case "/v1/watch/market/brief":
			_, _ = io.WriteString(w, `{"brief":{"text":"x"}}`)
		case "/v1/watch/usage":
			_, _ = io.WriteString(w, `{"tier":"free","current_period":"2026-12","api_calls_used":3,"ai_score_calls_used":1,"limits":{"daily":100}}`)
		case "/v1/watch/watchlist":
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"added":1,"already_tracked":0,"not_found":0,"total_tracked":1}`)
			} else {
				_, _ = io.WriteString(w, `{"companies":[{"domain":"a.com"}],"total":1,"limit":50}`)
			}
		case "/v1/watch/watchlist/events":
			_, _ = io.WriteString(w, `{"events":[],"total":0,"tracked_companies":1,"period_days":7}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	executor := newFundzwatchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	key := `{"apiKey":"test-key"}`
	run := func(t *testing.T, action string, input map[string]any, credentials string) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		return result
	}

	result := run(t, "fundzwatch.get_funded_and_hiring", map[string]any{"query": " acme ", "state": "ca"}, "")
	if path != "/v1/funded_hiring" || method != http.MethodGet {
		t.Fatalf("request = %s %s", method, path)
	}
	if !strings.Contains(query, "query=acme") || !strings.Contains(query, "state=CA") {
		t.Fatalf("query = %s", query)
	}
	if authorization != "" {
		t.Fatalf("keyless authorization = %q", authorization)
	}
	if len(result["companies"].([]any)) != 1 || result["summary"].(map[string]any)["count"] != float64(1) {
		t.Fatalf("cohort = %#v", result)
	}
	if result["attribution"].(map[string]any)["source"] != "fundz" {
		t.Fatalf("attribution = %#v", result["attribution"])
	}

	result = run(t, "fundzwatch.get_renewal_radar", map[string]any{}, "")
	if result["attribution"].(map[string]any)["license"] != "fundz" {
		t.Fatalf("meta attribution = %#v", result["attribution"])
	}

	run(t, "fundzwatch.get_stacked_borrowers", map[string]any{}, "")
	run(t, "fundzwatch.get_benefit_plans", map[string]any{}, "")
	run(t, "fundzwatch.get_money_in_motion", map[string]any{}, "")

	result = run(t, "fundzwatch.get_lenders", map[string]any{"query": "bank", "page": 2}, "")
	if path != "/v1/lenders" || !strings.Contains(query, "page=2") || !strings.Contains(query, "q=bank") {
		t.Fatalf("lenders request = %s?%s", path, query)
	}
	if len(result["lenders"].([]any)) != 1 {
		t.Fatalf("lenders = %#v", result)
	}

	run(t, "fundzwatch.get_brokers", map[string]any{"query": "brk", "state": "ny", "page": 1}, "")
	if !strings.Contains(query, "q=brk") || !strings.Contains(query, "state=NY") || !strings.Contains(query, "page=1") {
		t.Fatalf("brokers query = %s", query)
	}

	result = run(t, "fundzwatch.get_scored_leads", map[string]any{
		"minScore": 10, "maxResults": 5, "buyingStages": []any{"new"}, "industries": []any{"tech"},
	}, key)
	if method != http.MethodPost || path != "/v1/watch/signals" || authorization != "Bearer test-key" {
		t.Fatalf("signals request = %s %s %q", method, path, authorization)
	}
	if body["min_score"] != float64(10) || body["max_results"] != float64(5) {
		t.Fatalf("signals body = %#v", body)
	}
	if body["buying_stages"].([]any)[0] != "new" || body["industries"].([]any)[0] != "tech" {
		t.Fatalf("signals body = %#v", body)
	}
	if result["signalsFound"] != 1 || len(result["signals"].([]any)) != 1 {
		t.Fatalf("signals = %#v", result)
	}

	result = run(t, "fundzwatch.get_events", map[string]any{
		"types": []any{"funding", "hiring"}, "days": 7, "limit": 10, "offset": 3,
		"industries": []any{"tech"}, "locations": []any{"US"},
	}, key)
	if !strings.Contains(query, "types=funding%2Chiring") || !strings.Contains(query, "days=7") ||
		!strings.Contains(query, "limit=10") || !strings.Contains(query, "offset=3") ||
		!strings.Contains(query, "industries=tech") || !strings.Contains(query, "locations=US") {
		t.Fatalf("events query = %s", query)
	}
	if result["total"] != 2 {
		t.Fatalf("events = %#v", result)
	}

	result = run(t, "fundzwatch.get_market_pulse", map[string]any{}, key)
	if result["pulse"].(map[string]any)["index"] != float64(1) {
		t.Fatalf("pulse = %#v", result)
	}
	run(t, "fundzwatch.get_market_brief", map[string]any{}, key)

	result = run(t, "fundzwatch.get_usage", map[string]any{}, key)
	if result["tier"] != "free" || result["apiCallsUsed"] != 3 || result["aiScoreCallsUsed"] != 1 {
		t.Fatalf("usage = %#v", result)
	}
	if value, exists := result["lastApiCall"]; !exists || value != nil {
		t.Fatalf("lastApiCall = %#v", result["lastApiCall"])
	}

	result = run(t, "fundzwatch.get_watchlist", map[string]any{}, key)
	if result["total"] != 1 || result["limit"] != 50 {
		t.Fatalf("watchlist = %#v", result)
	}

	result = run(t, "fundzwatch.add_to_watchlist", map[string]any{"domains": []any{"a.com", "b.com"}}, key)
	if method != http.MethodPost || len(body["domains"].([]any)) != 2 || result["totalTracked"] != 1 {
		t.Fatalf("add = %s %#v %#v", method, body, result)
	}

	result = run(t, "fundzwatch.get_watchlist_events", map[string]any{"days": 7, "types": []any{"funding"}}, key)
	if !strings.Contains(query, "days=7") || !strings.Contains(query, "types=funding") {
		t.Fatalf("watchlist events query = %s", query)
	}
	if result["trackedCompanies"] != 1 || result["periodDays"] != 7 {
		t.Fatalf("watchlist events = %#v", result)
	}
}

func TestFundzwatchExecutorErrors(t *testing.T) {
	status := http.StatusOK
	body := `{}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newFundzwatchExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	key := `{"apiKey":"test-key"}`

	_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.unknown"})
	assertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	assertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring", Credentials: key})
	assertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusServiceUnavailable, `{"error":"down"}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	assertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	assertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"funded_hiring":{},"summary":{},"meta":{}}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_funded_and_hiring"})
	assertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_events"})
	assertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_scored_leads", Input: map[string]any{"buyingStages": "new"}})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "fundzwatch.get_lenders", Input: map[string]any{"page": 0}})
	assertRuntimeCode(t, err, "invalid_input")
}

func TestAppledbExecutorLookupsAndSearches(t *testing.T) {
	var path, accept string
	calendar := `BEGIN:VCALENDAR
BEGIN:VEVENT
UID:APPLEDB;FIRMWARE;iOS;22A3354
DTSTART:20240916
SUMMARY:iOS 18.0 (22A3354)
DESCRIPTION:https://appledb.dev/firmware/iOS/18.0
END:VEVENT
BEGIN:VEVENT
UID:APPLEDB;FIRMWARE;iOS;22A3355
DTSTART:20240917
SUMMARY:iOS 18.0.1 (22A3355)
BEGIN:VALARM
SUMMARY:alarm only
END:VALARM
END:VEVENT
BEGIN:VEVENT
UID:APPLEDB;FIRMWARE;iOS;22A3356
DTSTART:20240918
SUMMARY:iOS 18.1 beta 1 (22B5000)
END:VEVENT
END:VCALENDAR`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, accept = r.URL.EscapedPath(), r.Header.Get("accept")
		switch r.URL.Path {
		case "/device/iPhone17,1.json":
			_, _ = io.WriteString(w, `{"key":"iPhone17,1","name":"iPhone 16 Pro","type":"iPhone"}`)
		case "/device/main.json":
			_, _ = io.WriteString(w, `[
				{"key":"iPhone17,2","name":"iPhone 16 Pro Max","type":"iPhone","identifier":["iPhone17,2"]},
				{"key":"iPhone17,1","name":"iPhone 16 Pro","type":"iPhone","identifier":["iPhone17,1"]},
				{"key":"iPad1,1","name":"iPad","type":"iPad"}
			]`)
		case "/ios/iOS;22A3354.json":
			_, _ = io.WriteString(w, `{"osStr":"iOS","version":"18.0","sources":[{"type":"ipsw"}]}`)
		case "/ios/iOS/main.ics":
			_, _ = io.WriteString(w, calendar)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	executor := newAppledbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "appledb.get_device",
		Input:    map[string]any{"key": "iPhone17,1"},
	})
	if err != nil {
		t.Fatalf("get_device: %v", err)
	}
	if path != "/device/iPhone17%2C1.json" || accept != "application/json" {
		t.Fatalf("get_device request = %s %s", path, accept)
	}
	if out.(map[string]any)["name"] != "iPhone 16 Pro" {
		t.Fatalf("device = %#v", out)
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "../secret"}})
	assertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "appledb.search_devices",
		Input:    map[string]any{"query": "iphone", "type": "iPhone", "limit": 1},
	})
	if err != nil {
		t.Fatalf("search_devices: %v", err)
	}
	search := out.(map[string]any)
	devices := search["devices"].([]any)
	if len(devices) != 1 || devices[0].(map[string]any)["key"] != "iPhone17,1" {
		t.Fatalf("devices = %#v", devices)
	}
	if search["count"] != 1 || search["total_matches"] != 2 || search["truncated"] != true {
		t.Fatalf("search = %#v", search)
	}
	if path != "/device/main.json" {
		t.Fatalf("search path = %s", path)
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.search_devices", Input: map[string]any{"query": "iphone", "limit": 0}})
	assertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "appledb.get_os_build",
		Input:    map[string]any{"os": "iOS", "build": "22A3354"},
	})
	if err != nil {
		t.Fatalf("get_os_build: %v", err)
	}
	if path != "/ios/iOS%3B22A3354.json" {
		t.Fatalf("get_os_build path = %s", path)
	}
	if _, exists := out.(map[string]any)["sources"]; exists {
		t.Fatalf("sources not removed: %#v", out)
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "appledb.get_os_build",
		Input:    map[string]any{"os": "iOS", "build": "22A3354", "include_sources": true},
	})
	if err != nil || out.(map[string]any)["sources"] == nil {
		t.Fatalf("include_sources: %#v %v", out, err)
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "appledb.search_os_builds",
		Input:    map[string]any{"os_type": "iOS", "query": "18.0", "limit": 1},
	})
	if err != nil {
		t.Fatalf("search_os_builds: %v", err)
	}
	if path != "/ios/iOS/main.ics" || accept != "text/calendar" {
		t.Fatalf("search_os_builds request = %s %s", path, accept)
	}
	builds := out.(map[string]any)["builds"].([]any)
	if len(builds) != 1 || builds[0].(map[string]any)["build"] != "22A3355" {
		t.Fatalf("builds = %#v", builds)
	}
	if out.(map[string]any)["total_matches"] != 2 || out.(map[string]any)["truncated"] != true {
		t.Fatalf("search builds = %#v", out)
	}

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "appledb.search_os_builds",
		Input:    map[string]any{"os_type": "iOS", "query": "alarm"},
	})
	if err != nil || out.(map[string]any)["total_matches"] != 0 {
		t.Fatalf("nested alarm matched: %#v %v", out, err)
	}
}

func TestAppledbExecutorErrors(t *testing.T) {
	status := http.StatusOK
	body := `{}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newAppledbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.unknown"})
	assertRuntimeCode(t, err, "action_not_found")

	status = http.StatusNotFound
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "missing"}})
	assertRuntimeCode(t, err, "provider_error")

	status = http.StatusUnauthorized
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "blocked"}})
	assertRuntimeCode(t, err, "provider_error")

	status = http.StatusInternalServerError
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "broken"}})
	assertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "bad"}})
	assertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"not":"an array"}`
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "appledb.search_devices", Input: map[string]any{"query": "x"}})
	assertRuntimeCode(t, err, "provider_error")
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
