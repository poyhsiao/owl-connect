package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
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

	out, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "indiegogo.get_crowdfunding_project",
		Input:    map[string]any{"urlName": "some-project"},
	})
	if err != nil {
		t.Fatalf("get_crowdfunding_project: %v", err)
	}
	if project, _ := out.(map[string]any)["project"].(map[string]any); project["name"] != "creator" {
		t.Fatalf("project = %#v", out)
	}

	if !strings.Contains(paths[0], "urlName=some+creator") {
		t.Fatalf("query was not forwarded: %s", paths[0])
	}
	if !strings.HasPrefix(paths[2], "/api/public/projects/getCrowdfundingProject?") || !strings.Contains(paths[2], "urlName=some-project") {
		t.Fatalf("project path = %s", paths[2])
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

	if _, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "who_gho.list_dimensions"}); err != nil {
		t.Fatalf("list dimensions: %v", err)
	}
	if queries[2].Get("$top") != "100" {
		t.Fatalf("dimensions query = %v", queries[2])
	}

	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "who_gho.search_indicators",
		Input:    map[string]any{"query": "malaria", "exactMatch": true},
	})
	if err != nil {
		t.Fatalf("search indicators: %v", err)
	}
	if filter := queries[3].Get("$filter"); filter != "IndicatorName eq 'malaria'" {
		t.Fatalf("indicator filter = %q", filter)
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

	for _, filter := range []map[string]any{
		{"field": "Bogus", "operator": "eq", "value": "x"},
		{"field": "SpatialDim", "operator": "contains", "value": "x"},
	} {
		_, err = executor.Execute(context.Background(), ExecuteRequest{
			ActionID: "who_gho.get_indicator_data",
			Input:    map[string]any{"indicatorCode": "A", "filters": []any{filter}},
		})
		assertRuntimeCode(t, err, "invalid_input")
	}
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
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway || runtimeError.Message != "unauthorized" {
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

	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	executor.baseURL = closedURL
	_, err = executor.Execute(context.Background(), ExecuteRequest{
		ActionID:    "openfda.search_drug_records",
		Credentials: `{"apiKey":"transport-secret"}`,
		Input:       map[string]any{"dataset": "event"},
	})
	if err == nil || strings.Contains(err.Error(), "transport-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("transport error leaked the key: %v", err)
	}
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

func TestFXMacroDataExecutorRequestShapesAndErrors(t *testing.T) {
	type recordedRequest struct {
		path  string
		query url.Values
		key   string
	}
	var requests []recordedRequest
	status := http.StatusOK
	body := `{"currency":"USD","indicator":"inflation","data":[{"date":"2026-08-31","val":3.4}],"pagination":{"has_more":true,"next_offset":1}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, recordedRequest{path: r.URL.Path, query: r.URL.Query(), key: r.Header.Get("x-api-key")})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newFXMacroDataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	cases := []struct {
		action      string
		input       map[string]any
		credentials string
		path        string
		key         string
	}{
		{"fxmacrodata.get_announcements", map[string]any{"currency": "USD", "indicator": "Inflation", "startDate": "2026-01-01", "limit": 12}, "", "/v1/announcements/usd/inflation", ""},
		{"fxmacrodata.get_latest_announcements", map[string]any{"currency": "eur"}, "", "/v1/announcements/eur/latest", ""},
		{"fxmacrodata.get_release_calendar", map[string]any{"currency": "usd", "indicator": "non_farm_payrolls"}, "", "/v1/calendar/usd", ""},
		{"fxmacrodata.get_data_catalogue", map[string]any{"currency": "usd"}, "", "/v1/data_catalogue/usd", ""},
		{"fxmacrodata.get_forex", map[string]any{"base": "eur", "quote": "usd", "offset": 2}, `{"apiKey":"test-key"}`, "/v1/forex/eur/usd", "test-key"},
		{"fxmacrodata.get_cot", map[string]any{"currency": "usd"}, "", "/v1/cot/usd", ""},
	}
	for i, tc := range cases {
		out, err := executor.Execute(ctx, ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: tc.credentials})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if pagination, _ := out.(map[string]any)["pagination"].(map[string]any); pagination["has_more"] != true {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
		request := requests[i]
		if request.path != tc.path || request.key != tc.key {
			t.Fatalf("%s request = %#v", tc.action, request)
		}
	}
	if got := requests[0].query; got.Get("start_date") != "2026-01-01" || got.Get("limit") != "12" || got.Has("offset") {
		t.Fatalf("announcements query = %v", got)
	}
	if got := requests[2].query; got.Get("indicator") != "non_farm_payrolls" {
		t.Fatalf("calendar query = %v", got)
	}
	if got := requests[4].query; got.Get("offset") != "2" {
		t.Fatalf("forex query = %v", got)
	}

	// Invalid input never reaches the upstream.
	before := len(requests)
	for _, input := range []map[string]any{
		{"currency": "usdx", "indicator": "inflation"},
		{"currency": "usd", "indicator": "../latest"},
		{"currency": "usd", "indicator": "inflation", "limit": 101},
		{"currency": "usd", "indicator": "inflation", "startDate": "2026-1-1"},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.get_announcements", Input: input})
		assertRuntimeCode(t, err, "invalid_input")
	}
	// A key that cannot be an HTTP header value is refused without echoing it.
	_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.get_forex", Input: map[string]any{"base": "eur", "quote": "usd"}, Credentials: `{"apiKey":"abc\nsecret-value"}`})
	assertRuntimeCode(t, err, "invalid_input")
	if len(requests) != before {
		t.Fatalf("invalid input reached upstream: %d requests", len(requests)-before)
	}

	// A keyless request for paid data is reported as invalid input.
	status, body = http.StatusUnauthorized, `{"detail":"This endpoint requires an Individual or Business API key.","code":"api_key_required"}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.get_cot", Input: map[string]any{"currency": "eur"}})
	assertRuntimeCode(t, err, "invalid_input")

	// A rejected key is an upstream authorization failure.
	status, body = http.StatusUnauthorized, `{"detail":"API key not recognised.","code":"invalid_api_key"}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.get_latest_announcements", Input: map[string]any{"currency": "eur"}, Credentials: `{"apiKey":"revoked"}`})
	assertRuntimeCode(t, err, "provider_error")

	// Upstream rate limiting keeps its own code.
	status, body = http.StatusTooManyRequests, `{"detail":"slow down"}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.get_data_catalogue", Input: map[string]any{"currency": "usd"}})
	assertRuntimeCode(t, err, "rate_limited")

	// An unknown indicator stays a not-found provider error.
	status, body = http.StatusNotFound, `{"detail":"Unsupported currency (USD) or indicator (cpi_core)."}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.get_announcements", Input: map[string]any{"currency": "usd", "indicator": "cpi_core"}})
	assertRuntimeCode(t, err, "provider_error")

	// The key is removed from upstream error text.
	status, body = http.StatusForbidden, `{"detail":"Key test-key is not active."}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.get_cot", Input: map[string]any{"currency": "eur"}, Credentials: `{"apiKey":"test-key"}`})
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "test-key") || !strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error = %v", err)
	}

	// Unknown actions are indistinguishable from nonexistent ones.
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "fxmacrodata.nope"})
	assertRuntimeCode(t, err, "action_not_found")
}

func TestHackerNewsExecutorFirebaseAlgoliaAndTree(t *testing.T) {
	items := map[string]string{
		"1": `{"id":1,"type":"story","title":"Root","by":"alice","score":10,"time":1700000000,"kids":[2,3]}`,
		"2": `{"id":2,"type":"comment","by":"bob","parent":1,"time":1700000100,"kids":[4],"text":"` + strings.Repeat("x", 600) + `"}`,
		"3": `{"id":3,"type":"comment","by":"carol","parent":1,"kids":[]}`,
		"4": `{"id":4,"type":"comment","by":"dave","parent":2,"text":"leaf"}`,
	}
	var firebasePaths []string
	var algoliaQueries []url.Values
	forcedStatus := 0
	forcedBody := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if forcedStatus != 0 {
			w.WriteHeader(forcedStatus)
			_, _ = io.WriteString(w, forcedBody)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v0/") {
			path := strings.TrimPrefix(r.URL.Path, "/v0/")
			firebasePaths = append(firebasePaths, path+"?"+r.URL.RawQuery)
			switch {
			case strings.HasSuffix(path, "stories.json"):
				_, _ = io.WriteString(w, `[1,2,3]`)
			case path == "maxitem.json":
				_, _ = io.WriteString(w, `42`)
			case path == "updates.json":
				_, _ = io.WriteString(w, `{"items":[1],"profiles":["alice"]}`)
			case strings.HasPrefix(path, "item/"):
				id := strings.TrimSuffix(strings.TrimPrefix(path, "item/"), ".json")
				body, ok := items[id]
				if !ok {
					_, _ = io.WriteString(w, `null`)
					return
				}
				_, _ = io.WriteString(w, body)
			case strings.HasPrefix(path, "user/"):
				if strings.Contains(path, "ghost") {
					_, _ = io.WriteString(w, `null`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"alice","karma":12,"about":"hi","created":1600000000,"submitted":[1]}`)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		algoliaQueries = append(algoliaQueries, r.URL.Query())
		_, _ = io.WriteString(w, `{"hits":[{"objectID":"1"}],"nbHits":1,"page":0,"nbPages":1,"hitsPerPage":5}`)
	}))
	defer server.Close()

	executor := newHackerNewsExecutor()
	executor.client = server.Client()
	executor.firebaseURL, executor.algoliaURL = server.URL+"/v0", server.URL+"/api/v1"
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_top_stories"})
	if err != nil {
		t.Fatalf("top stories: %v", err)
	}
	if record := out.(map[string]any); record["count"] != 3 || len(record["story_ids"].([]any)) != 3 {
		t.Fatalf("top stories = %#v", out)
	}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_ask_stories", Input: map[string]any{"print": "pretty"}})
	if err != nil {
		t.Fatalf("ask stories: %v", err)
	}
	if _, exists := out.(map[string]any)["count"]; exists {
		t.Fatalf("ask stories = %#v, want no count", out)
	}
	if !strings.Contains(firebasePaths[1], "print=pretty") {
		t.Fatalf("ask stories query = %s", firebasePaths[1])
	}

	for _, action := range []string{"hackernews.get_best_stories", "hackernews.get_job_stories", "hackernews.get_new_stories", "hackernews.get_show_stories"} {
		if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: action}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_item", Input: map[string]any{"id": 1, "print": "pretty"}})
	if err != nil || out.(map[string]any)["title"] != "Root" {
		t.Fatalf("get item: %#v %v", out, err)
	}
	if out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_item", Input: map[string]any{"id": 999}}); err != nil || out != nil {
		t.Fatalf("missing item: %#v %v", out, err)
	}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	if err != nil || out.(map[string]any)["max_item_id"] != 42.0 {
		t.Fatalf("max item id: %#v %v", out, err)
	}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_updates"})
	if err != nil || len(out.(map[string]any)["profiles"].([]any)) != 1 {
		t.Fatalf("updates: %#v %v", out, err)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_user", Input: map[string]any{"username": "alice"}})
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if user := out.(map[string]any); user["username"] != "alice" || user["karma"] != 12.0 || user["about"] != "hi" {
		t.Fatalf("user = %#v", user)
	}
	if out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_user", Input: map[string]any{"username": "ghost"}}); err != nil || out != nil {
		t.Fatalf("missing user: %#v %v", out, err)
	}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_user_by_username", Input: map[string]any{"username": "alice"}})
	if err != nil || out.(map[string]any)["created"] != 1600000000.0 {
		t.Fatalf("user by username: %#v %v", out, err)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_latest_posts", Input: map[string]any{"page": 2, "size": 0, "tags": []any{"story", "author_alice"}}})
	if err != nil || out.(map[string]any)["nbHits"] != 1.0 {
		t.Fatalf("latest posts: %#v %v", out, err)
	}
	if query := algoliaQueries[0]; query.Get("page") != "2" || query.Get("hitsPerPage") != "20" || query.Get("tags") != "story,author_alice" || query.Has("query") {
		t.Fatalf("latest posts query = %v", query)
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.search_posts", Input: map[string]any{"query": "owl", "page": 0, "size": 5}})
	if err != nil {
		t.Fatalf("search posts: %v", err)
	}
	if query := algoliaQueries[1]; query.Get("query") != "owl" || query.Get("hitsPerPage") != "5" {
		t.Fatalf("search posts query = %v", query)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
		"item_id": "1", "max_depth": 1, "max_children": 1, "truncate_text": true,
	}})
	if err != nil {
		t.Fatalf("item tree: %v", err)
	}
	tree := out.(map[string]any)
	if tree["found"] != true {
		t.Fatalf("tree = %#v", tree)
	}
	root := tree["item"].(map[string]any)
	children := root["children"].([]any)
	if len(children) != 1 || root["children_truncated"] != true || root["total_children_count"] != 2 || root["max_depth_reached"] != false || root["children_shown"] != 1 {
		t.Fatalf("root = %#v", root)
	}
	child := children[0].(map[string]any)
	if child["max_depth_reached"] != true || len(child["children"].([]any)) != 0 || child["total_children_count"] != 1 || child["story_id"] != int64(1) {
		t.Fatalf("child = %#v", child)
	}
	if text := child["text"].(string); len(text) != 500 {
		t.Fatalf("text length = %d, want 500", len(text))
	}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
		"item_id": 2, "max_depth": 0, "max_children": 0, "truncate_text": false,
	}})
	if err != nil {
		t.Fatalf("untruncated tree: %v", err)
	}
	if text := out.(map[string]any)["item"].(map[string]any)["text"].(string); len(text) != 600 {
		t.Fatalf("text length = %d, want 600", len(text))
	}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
		"item_id": 999, "max_depth": 2, "max_children": 10, "truncate_text": false,
	}})
	if err != nil || out.(map[string]any)["found"] != false || !strings.Contains(out.(map[string]any)["error_message"].(string), "999") {
		t.Fatalf("missing tree: %#v %v", out, err)
	}

	// Invalid input is rejected before any request.
	requests := len(firebasePaths) + len(algoliaQueries)
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"hackernews.get_item", map[string]any{"id": 0}},
		{"hackernews.get_item_with_id", map[string]any{"item_id": "abc"}},
		{"hackernews.get_item_with_id", map[string]any{"item_id": 1, "max_depth": 11}},
		{"hackernews.get_item_with_id", map[string]any{"item_id": 1, "max_children": 101}},
		{"hackernews.get_latest_posts", map[string]any{"page": -1}},
		{"hackernews.get_latest_posts", map[string]any{"size": 21}},
		{"hackernews.search_posts", map[string]any{}},
		{"hackernews.get_user", map[string]any{}},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: tc.action, Input: tc.input})
		assertRuntimeCode(t, err, "invalid_input")
	}
	if len(firebasePaths)+len(algoliaQueries) != requests {
		t.Fatalf("invalid input reached upstream")
	}

	// Upstream status mapping.
	forcedStatus, forcedBody = http.StatusTooManyRequests, `slow down`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	assertRuntimeCode(t, err, "rate_limited")
	forcedStatus, forcedBody = http.StatusInternalServerError, `boom`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	assertRuntimeCode(t, err, "provider_error")
	forcedStatus, forcedBody = http.StatusUnauthorized, `unauthorized`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	assertRuntimeCode(t, err, "provider_error")
	forcedStatus, forcedBody = http.StatusOK, `not json`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	assertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "hackernews.nope"})
	assertRuntimeCode(t, err, "action_not_found")
}

func TestHackerNewsTreeExpansionSharesNodeBudget(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		rawID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v0/item/"), ".json")
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		kids := make([]string, 10)
		for i := range kids {
			kids[i] = strconv.FormatInt(id*10+int64(i)+1, 10)
		}
		_, _ = io.WriteString(w, `{"id":`+strconv.FormatInt(id, 10)+`,"type":"comment","kids":[`+strings.Join(kids, ",")+`]}`)
	}))
	defer server.Close()

	executor := newHackerNewsExecutor()
	executor.client, executor.firebaseURL = server.Client(), server.URL+"/v0"

	out, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
		"item_id": "1", "max_depth": 10, "max_children": 100,
	}})
	if err != nil {
		t.Fatalf("item tree: %v", err)
	}
	tree, _ := out.(map[string]any)
	if tree["found"] != true {
		t.Fatalf("tree = %#v", out)
	}
	if requests > 1+hackernewsMaxTreeNodes {
		t.Fatalf("fetched %d items, want at most %d", requests, 1+hackernewsMaxTreeNodes)
	}
	if !hackernewsTreeTruncated(tree["item"].(map[string]any)) {
		t.Fatal("budget exhaustion did not set children_truncated")
	}
}

func hackernewsTreeTruncated(item map[string]any) bool {
	if item["children_truncated"] == true {
		return true
	}
	children, _ := item["children"].([]any)
	for _, child := range children {
		if hackernewsTreeTruncated(child.(map[string]any)) {
			return true
		}
	}

	return false
}

func TestDealNewsExecutorParsesRSSAndMapsErrors(t *testing.T) {
	const feed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:dealnews="https://www.dealnews.com/rss" xmlns:media="http://search.yahoo.com/mrss/">
<channel>
<title>DealNews</title>
<link>https://www.dealnews.com/</link>
<description>Today's deals</description>
<language>en-us</language>
<copyright>Copyright DealNews</copyright>
<pubDate>Sun, 20 Dec 2026 00:00:00 GMT</pubDate>
<image><url>https://www.dealnews.com/logo.png</url><title>DealNews</title><link>https://www.dealnews.com/</link></image>
<item>
<title>Great deal</title>
<link>https://www.dealnews.com/deal/1?ref=abc</link>
<description><![CDATA[<p>Nice</p>]]></description>
<guid isPermaLink="false">deal-1</guid>
<pubDate>Sun, 20 Dec 2026 01:00:00 GMT</pubDate>
<dealnews:retailer>Amazon</dealnews:retailer>
<dealnews:expires>2026-12-31</dealnews:expires>
<dealnews:dealType>daily</dealnews:dealType>
<dealnews:category>Electronics</dealnews:category>
<dealnews:staffPick>yes</dealnews:staffPick>
<dealnews:price currency="USD">19.99</dealnews:price>
<media:content url="https://cdn.example.com/1.jpg" medium="image" width="100" height="200"/>
</item>
<item>
<title>Second deal</title>
<link>https://www.dealnews.com/deal/2</link>
</item>
</channel>
</rss>`

	status := http.StatusOK
	body := feed
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		if accept := r.Header.Get("accept"); !strings.Contains(accept, "application/rss+xml") {
			t.Errorf("accept = %q", accept)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newDealNewsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	if err != nil {
		t.Fatalf("list latest: %v", err)
	}
	result := out.(map[string]any)
	if result["attribution"] != "DealNews" || result["count"] != 2 {
		t.Fatalf("result = %#v", result)
	}
	if result["feedUrl"] != server.URL+"/?rss=1&sort=time" {
		t.Fatalf("feedUrl = %v", result["feedUrl"])
	}
	feedOut := result["feed"].(map[string]any)
	if feedOut["title"] != "DealNews" || feedOut["language"] != "en-us" {
		t.Fatalf("feed = %#v", feedOut)
	}
	if _, leaked := feedOut["item"]; leaked {
		t.Fatalf("feed leaked item: %#v", feedOut)
	}
	if image := feedOut["image"].(map[string]any); image["url"] != "https://www.dealnews.com/logo.png" {
		t.Fatalf("image = %#v", image)
	}
	items := result["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items = %#v", items)
	}
	first := items[0].(map[string]any)
	if first["title"] != "Great deal" || first["link"] != "https://www.dealnews.com/deal/1?ref=abc" {
		t.Fatalf("first = %#v", first)
	}
	if first["description"] != "<p>Nice</p>" {
		t.Fatalf("description = %#v", first["description"])
	}
	if price := first["dealnews:price"].(map[string]any); price["value"] != "19.99" || price["currency"] != "USD" {
		t.Fatalf("price = %#v", price)
	}
	if media := first["media:content"].(map[string]any); media["url"] != "https://cdn.example.com/1.jpg" || media["medium"] != "image" {
		t.Fatalf("media = %#v", media)
	}
	if guid := first["guid"].(map[string]any); guid["value"] != "deal-1" || guid["isPermaLink"] != "false" {
		t.Fatalf("guid = %#v", guid)
	}
	if paths[0] != "/?rss=1&sort=time" {
		t.Fatalf("path = %s", paths[0])
	}

	for _, tt := range []struct{ action, want string }{
		{"dealnews.list_popular_deals", "/?rss=1&sort=hotness"},
		{"dealnews.list_editors_choice_deals", "/f1682/Staff-Pick/?rss=1"},
		{"dealnews.list_blog_posts", "/rss/features/"},
	} {
		if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: tt.action}); err != nil {
			t.Fatalf("%s: %v", tt.action, err)
		}
		if last := paths[len(paths)-1]; last != tt.want {
			t.Fatalf("%s path = %s, want %s", tt.action, last, tt.want)
		}
	}
	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.list_category_deals", Input: map[string]any{"categoryId": float64(142)}}); err != nil {
		t.Fatalf("category: %v", err)
	}
	if last := paths[len(paths)-1]; last != "/rss/c142/" {
		t.Fatalf("category path = %s", last)
	}

	for _, input := range []map[string]any{nil, {"categoryId": float64(0)}, {"categoryId": "142"}, {"categoryId": 1.5}} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.list_category_deals", Input: input})
		assertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.missing"})
	assertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, "slow down"
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	assertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusInternalServerError, "boom"
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	assertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusUnauthorized, "denied"
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("401 error = %v, want a 502 provider_error", err)
	}

	for _, malformed := range []string{"", "this is not xml <", `<rss version="2.0"></rss>`, `<rss><channel><item>oops</item></channel></rss>`} {
		status, body = http.StatusOK, malformed
		_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "dealnews.list_latest_deals"})
		assertRuntimeCode(t, err, "provider_error")
	}
}

func TestKeenableExecutorSearchAndFetch(t *testing.T) {
	type keenableRequest struct {
		method, path, query, title, apiKey, body string
	}
	var requests []keenableRequest
	status := http.StatusOK
	body := `{"query":"golang","mode":"pro","results":[{"title":"Go","url":"https://go.dev"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, keenableRequest{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			title:  r.Header.Get("x-keenable-title"),
			apiKey: r.Header.Get("x-api-key"),
			body:   string(raw),
		})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	executor := newKeenableExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{
		ActionID: "keenable.search",
		Input:    map[string]any{"query": "golang", "mode": "pro", "max_results": float64(5)},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if record := out.(map[string]any); record["query"] != "golang" {
		t.Fatalf("out = %#v", out)
	}
	last := requests[len(requests)-1]
	if last.method != http.MethodPost || last.path != "/v1/search/public" {
		t.Fatalf("keyless search request = %#v", last)
	}
	if last.title != "OpenConnector" || last.apiKey != "" {
		t.Fatalf("keyless search headers = %#v", last)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(last.body), &sent); err != nil || sent["query"] != "golang" || sent["max_results"] != float64(5) {
		t.Fatalf("search body = %s (err %v)", last.body, err)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{
		ActionID:    "keenable.search",
		Input:       map[string]any{"query": "golang"},
		Credentials: `{"apiKey":"k-123"}`,
	}); err != nil {
		t.Fatalf("keyed search: %v", err)
	}
	last = requests[len(requests)-1]
	if last.path != "/v1/search" || last.apiKey != "k-123" {
		t.Fatalf("keyed search request = %#v", last)
	}

	body = `{"url":"https://example.com/page","content":"# Hi","title":"Example"}`
	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID: "keenable.fetch",
		Input:    map[string]any{"url": "https://example.com/page", "max_chars": float64(100), "live": true},
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if record := out.(map[string]any); record["content"] != "# Hi" {
		t.Fatalf("out = %#v", out)
	}
	last = requests[len(requests)-1]
	if last.method != http.MethodGet || last.path != "/v1/fetch/public" {
		t.Fatalf("fetch request = %#v", last)
	}
	query, err := url.ParseQuery(last.query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if query.Get("url") != "https://example.com/page" || query.Get("max_chars") != "100" || query.Get("live") != "true" {
		t.Fatalf("fetch query = %s", last.query)
	}

	for _, tt := range []struct {
		action string
		input  map[string]any
	}{
		{"keenable.search", map[string]any{}},
		{"keenable.search", map[string]any{"query": "x", "mode": "fast"}},
		{"keenable.search", map[string]any{"query": "x", "max_results": float64(0)}},
		{"keenable.search", map[string]any{"query": "x", "max_results": float64(51)}},
		{"keenable.search", map[string]any{"query": "x", "snippet_max_length": float64(179)}},
		{"keenable.fetch", map[string]any{}},
		{"keenable.fetch", map[string]any{"url": "https://example.com", "max_chars": float64(0)}},
		{"keenable.fetch", map[string]any{"url": "https://example.com", "prompt": strings.Repeat("a", 2001)}},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: tt.action, Input: tt.input})
		assertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}, Credentials: "not-json"})
	assertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "keenable.missing"})
	assertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	assertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":"bad key"}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway || runtimeError.Message != "bad key" {
		t.Fatalf("401 error = %v", err)
	}

	status, body = http.StatusInternalServerError, ``
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	assertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `[]`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "keenable.search", Input: map[string]any{"query": "x"}})
	assertRuntimeCode(t, err, "provider_error")
}

func TestOpenFootballWorldCupExecutorMirrorsAndErrorMapping(t *testing.T) {
	type mirrorResponse struct {
		status int
		body   string
	}
	responses := map[string]mirrorResponse{}
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		response, ok := responses[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(response.status)
		_, _ = io.WriteString(w, response.body)
	}))
	defer server.Close()

	executor := newOpenFootballWorldCupExecutor()
	executor.client = server.Client()
	executor.baseURLs = []string{server.URL + "/jsdelivr", server.URL + "/esm", server.URL + "/raw"}
	ctx := context.Background()

	responses["/jsdelivr/2018/worldcup.teams.json"] = mirrorResponse{http.StatusOK, `[{"name":"Brazil","fifa_code":"BRA","group":"A"}]`}
	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_teams", Input: map[string]any{"season": float64(2018)}})
	if err != nil {
		t.Fatalf("teams: %v", err)
	}
	teams := out.(map[string]any)
	if teams["sourceUrl"] != server.URL+"/jsdelivr/2018/worldcup.teams.json" {
		t.Fatalf("teams sourceUrl = %v", teams["sourceUrl"])
	}
	if list := teams["teams"].([]any); len(list) != 1 {
		t.Fatalf("teams = %#v", teams["teams"])
	}

	responses["/jsdelivr/2018/worldcup.stadiums.json"] = mirrorResponse{http.StatusOK, `{"name":"World Cup 2018","stadiums":[{"name":"Luzhniki"}]}`}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_stadiums", Input: map[string]any{"season": float64(2018)}})
	if err != nil {
		t.Fatalf("stadiums: %v", err)
	}
	if stadiums := out.(map[string]any); stadiums["tournament"].(map[string]any)["name"] != "World Cup 2018" || len(stadiums["stadiums"].([]any)) != 1 {
		t.Fatalf("stadiums = %#v", out)
	}

	responses["/jsdelivr/2018/worldcup.quali_playoffs.json"] = mirrorResponse{http.StatusOK, `{"matches":[{"team1":"A","team2":"B"}]}`}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_qualification_playoffs", Input: map[string]any{"season": float64(2018)}})
	if err != nil {
		t.Fatalf("qualification playoffs: %v", err)
	}
	if playoffs := out.(map[string]any); playoffs["tournament"].(map[string]any)["name"] != "World Cup 2018 Qualifying" || len(playoffs["matches"].([]any)) != 1 {
		t.Fatalf("qualification playoffs = %#v", out)
	}

	responses["/jsdelivr/2018/worldcup.json"] = mirrorResponse{http.StatusInternalServerError, "boom"}
	responses["/esm/2018/worldcup.json"] = mirrorResponse{http.StatusOK, `{"name":"World Cup 2018","matches":[{"round":"Group A","team1":"Russia","team2":"Saudi Arabia"}]}`}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_matches", Input: map[string]any{"season": float64(2018)}})
	if err != nil {
		t.Fatalf("matches: %v", err)
	}
	matches := out.(map[string]any)
	if tournament := matches["tournament"].(map[string]any); tournament["name"] != "World Cup 2018" {
		t.Fatalf("tournament = %#v", tournament)
	}
	if list := matches["matches"].([]any); len(list) != 1 {
		t.Fatalf("matches = %#v", matches["matches"])
	}
	if matches["sourceUrl"] != server.URL+"/esm/2018/worldcup.json" {
		t.Fatalf("matches sourceUrl = %v", matches["sourceUrl"])
	}

	// A mirror 404 is remapped to 400 and stops the mirror fallback.
	before := len(requested)
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_groups", Input: map[string]any{"season": float64(2018)}})
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadRequest {
		t.Fatalf("404 error = %v, want a 400 provider_error", err)
	}
	if len(requested) != before+1 {
		t.Fatalf("requested %d mirrors after a 404, want 1", len(requested)-before)
	}

	responses["/jsdelivr/2018/worldcup.groups.json"] = mirrorResponse{http.StatusOK, `{"groups":[{"name":"A","teams":["Brazil"]}]}`}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_groups", Input: map[string]any{"season": float64(2018)}})
	if err != nil {
		t.Fatalf("groups: %v", err)
	}
	if tournament := out.(map[string]any)["tournament"].(map[string]any); tournament["name"] != "World Cup 2018" {
		t.Fatalf("groups tournament = %#v", tournament)
	}

	responses["/jsdelivr/2018/worldcup.json"] = mirrorResponse{http.StatusOK, `[]`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_matches", Input: map[string]any{"season": float64(2018)}})
	assertRuntimeCode(t, err, "provider_error")

	for _, prefix := range []string{"/jsdelivr", "/esm", "/raw"} {
		responses[prefix+"/2018/worldcup.squads.json"] = mirrorResponse{http.StatusOK, "not json"}
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_squads", Input: map[string]any{"season": float64(2018)}})
	assertRuntimeCode(t, err, "provider_error")

	for _, input := range []map[string]any{nil, {"season": "2018"}, {"season": float64(2018.5)}} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.list_matches", Input: input})
		assertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "openfootball_worldcup.missing"})
	assertRuntimeCode(t, err, "action_not_found")
}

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
	var searchQuery, fetchQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/esearch.fcgi":
			searchQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"esearchresult":{"count":"42","idlist":["111","222"],"querytranslation":"alpha[Title]"}}`)
		case "/efetch.fcgi":
			fetchQuery = r.URL.Query()
			_, _ = io.WriteString(w, pubmedTestXML)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	executor := newPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	out, err := executor.Execute(context.Background(), ExecuteRequest{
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
			t.Fatalf("esearch %s = %q, want %q (%s)", name, searchQuery.Get(name), want, searchQuery)
		}
	}
	if fetchQuery.Get("id") != "111,222" || fetchQuery.Get("retmode") != "xml" || fetchQuery.Get("api_key") != "secret" {
		t.Fatalf("efetch query = %s", fetchQuery)
	}

	result := out.(map[string]any)
	if result["total"] != 42 || result["offset"] != 5 || result["limit"] != 2 || result["queryTranslation"] != "alpha[Title]" {
		t.Fatalf("search result = %#v", result)
	}
	articles := result["articles"].([]any)
	if len(articles) != 2 {
		t.Fatalf("articles = %d", len(articles))
	}
	article := articles[0].(map[string]any)
	if article["pmid"] != "111" || article["title"] != "Alpha beta study" || article["publicationDate"] != "2024-03-05" {
		t.Fatalf("article = %#v", article)
	}
	if article["doi"] != "10.1/real" || article["pmcid"] != "PMC99" || article["pubmedUrl"] != "https://pubmed.ncbi.nlm.nih.gov/111/" ||
		article["pmcUrl"] != "https://pmc.ncbi.nlm.nih.gov/articles/PMC99/" {
		t.Fatalf("identifiers = %#v", article)
	}
	journal := article["journal"].(map[string]any)
	if journal["title"] != "Journal of Tests" || journal["abbreviation"] != "J Test" || journal["issn"] != "1234-5678" ||
		journal["volume"] != "10" || journal["issue"] != "2" {
		t.Fatalf("journal = %#v", journal)
	}
	abstract := article["abstract"].([]any)
	if len(abstract) != 2 || abstract[0].(map[string]any)["label"] != "BACKGROUND" ||
		abstract[0].(map[string]any)["text"] != "First section." || abstract[1].(map[string]any)["label"] != "RESULTS" {
		t.Fatalf("abstract = %#v", abstract)
	}
	authors := article["authors"].([]any)
	if len(authors) != 3 || authors[0].(map[string]any)["name"] != "Jane Doe" || authors[0].(map[string]any)["orcid"] != "0000-0001" ||
		authors[0].(map[string]any)["affiliations"].([]string)[0] != "Lab A" || authors[1].(map[string]any)["name"] != "Group X" ||
		authors[1].(map[string]any)["orcid"] != nil || authors[2].(map[string]any)["name"] != "NoGiven" {
		t.Fatalf("authors = %#v", authors)
	}
	if article["meshTerms"].([]string)[0] != "Humans" || article["keywords"].([]string)[0] != "alpha" ||
		article["languages"].([]string)[0] != "eng" || article["publicationTypes"].([]string)[0] != "Journal Article" {
		t.Fatalf("article fields = %#v", article)
	}

	book := articles[1].(map[string]any)
	if book["pmid"] != "222" || book["title"] != "Book chapter" || book["publicationDate"] != "2020 Jan-Feb" ||
		book["pmcUrl"] != nil || book["journal"].(map[string]any)["title"] != "Big Book" ||
		book["journal"].(map[string]any)["volume"] != "3" {
		t.Fatalf("book = %#v", book)
	}
}

func TestPubmedExecutorArticleAndLinkedActions(t *testing.T) {
	var linkNames []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/elink.fcgi":
			linkNames = append(linkNames, r.URL.Query().Get("linkname"))
			switch r.URL.Query().Get("linkname") {
			case "pubmed_pubmed":
				_, _ = io.WriteString(w, `{"linksets":[{"linksetdbs":[{"linkname":"pubmed_pubmed","links":["111","222","333"]}]}]}`)
			case "pubmed_pubmed_citedin":
				_, _ = io.WriteString(w, `{"linksets":[{"linksetdbs":[{"linkname":"pubmed_pubmed_citedin","links":["111","222"]}]}]}`)
			default:
				_, _ = io.WriteString(w, `{"linksets":[{"linksetdbs":[{"linkname":"pubmed_pubmed_refs","links":["222"]}]}]}`)
			}
		case "/efetch.fcgi":
			_, _ = io.WriteString(w, pubmedTestXML)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	executor := newPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	for name, request := range map[string]ExecuteRequest{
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
	var matcherQuery, converterQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/citmatch":
			matcherQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"success":true,"result":{"uids":[{"pubmed":"111"}]}}`)
		case "/idconv":
			converterQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"records":[{"requested-id":"10.1/x","pmid":111,"pmcid":"PMC1","doi":"10.1/x","errmsg":"partial"},{"requested-id":"unknown"}]}`)
		case "/efetch.fcgi":
			_, _ = io.WriteString(w, pubmedTestXML)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	executor := newPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.citationMatcherURL, executor.idConverterURL = server.URL+"/citmatch", server.URL+"/idconv"
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "pubmed.match_citation", Input: map[string]any{"citation": "Doe J. Alpha study. 2024"}})
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if matcherQuery.Get("method") != "heuristic" || matcherQuery.Get("raw-text") != "Doe J. Alpha study. 2024" {
		t.Fatalf("matcher query = %s", matcherQuery)
	}
	if result := out.(map[string]any); result["matched"] != true || len(result["articles"].([]any)) != 2 {
		t.Fatalf("match = %#v", result)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "pubmed.convert_article_ids", Input: map[string]any{
		"ids": []any{"10.1/x", "unknown"}, "idType": "doi",
	}})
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
	if second["requestedId"] != "unknown" || second["pmid"] != nil || second["pmcid"] != nil || second["error"] != nil {
		t.Fatalf("second record = %#v", second)
	}
}

func TestPubmedExecutorRetriesAndMapsErrors(t *testing.T) {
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

	executor := newPubmedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	var delays []time.Duration
	executor.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}
	ctx := context.Background()
	execute := func() error {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "pubmed.get_article", Input: map[string]any{"pmid": "111"}})
		return err
	}

	if err := execute(); err != nil {
		t.Fatalf("retried request: %v", err)
	}
	if attempts != 3 || len(delays) != 2 || delays[0] != 2*time.Second || delays[1] != 500*time.Millisecond {
		t.Fatalf("attempts = %d, delays = %v", attempts, delays)
	}

	replies = []reply{{status: http.StatusTooManyRequests, retryAfter: "60", body: `{"error":"slow"}`}}
	attempts = 0
	delays = nil
	err := execute()
	assertRuntimeCode(t, err, "rate_limited")
	if len(delays) != 2 || delays[0] != 30*time.Second || delays[1] != 30*time.Second {
		t.Fatalf("capped delays = %v", delays)
	}

	replies = []reply{{status: http.StatusUnauthorized, body: `{"error":"nope"}`}}
	attempts = 0
	err = execute()
	assertRuntimeCode(t, err, "provider_error")
	var runtimeError *RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway || runtimeError.Message != "nope" {
		t.Fatalf("401 error = %v", err)
	}

	replies = []reply{{status: http.StatusOK, body: `<PubmedArticleSet><PubmedArticle>`}}
	attempts = 0
	err = execute()
	assertRuntimeCode(t, err, "provider_error")

	replies = []reply{{status: http.StatusOK, body: `<NotAnArticleSet/>`}}
	err = execute()
	assertRuntimeCode(t, err, "provider_error")

	replies = []reply{{status: http.StatusOK, body: ``}}
	err = execute()
	assertRuntimeCode(t, err, "provider_error")

	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	executor.baseURL = closedURL
	_, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "pubmed.get_article",
		Credentials: `{"apiKey":"transport-secret"}`,
		Input:       map[string]any{"pmid": "111"},
	})
	if err == nil || strings.Contains(err.Error(), "transport-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("transport error leaked the key: %v", err)
	}
}

func TestPubmedExecutorValidatesInput(t *testing.T) {
	executor := newPubmedExecutor()
	_, err := executor.Execute(context.Background(), ExecuteRequest{ActionID: "pubmed.missing"})
	assertRuntimeCode(t, err, "action_not_found")

	for name, request := range map[string]ExecuteRequest{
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
			assertRuntimeCode(t, err, "invalid_input")
		}
	}
}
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

type npmStubResponse struct {
	status int
	body   string
}

func TestNpmExecutorRegistryDownloadsAndAudit(t *testing.T) {
	overrides := map[string]npmStubResponse{}
	var searchQuery url.Values
	var authorization string
	var packageAccept string
	var rawPaths []string
	var auditMethod string
	var auditBody map[string][]string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawPaths = append(rawPaths, r.URL.EscapedPath())
		if override, ok := overrides[r.URL.Path]; ok {
			w.WriteHeader(override.status)
			_, _ = io.WriteString(w, override.body)
			return
		}
		switch {
		case r.URL.Path == "/-/whoami":
			authorization = r.Header.Get("authorization")
			_, _ = io.WriteString(w, `{"username":"octocat"}`)
		case r.URL.Path == "/-/v1/search":
			searchQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"objects":[{"package":{"name":"lodash"}}],"total":1,"time":"now"}`)
		case r.URL.Path == "/-/npm/v1/security/advisories/bulk":
			auditMethod = r.Method
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &auditBody); err != nil {
				t.Errorf("audit body: %v", err)
			}
			_, _ = io.WriteString(w, `{"lodash":[{"id":7,"url":"https://npmjs.com/advisories/7","title":"Prototype pollution","severity":"high","vulnerable_versions":"<4.17.21","cwe":["CWE-1321"],"cvss":{"score":7.4,"vectorString":"CVSS:3.1/AV:N/AC:L"}}]}`)
		case r.URL.Path == "/lodash":
			packageAccept = r.Header.Get("accept")
			_, _ = io.WriteString(w, `{"name":"lodash","dist-tags":{"latest":"4.17.21","beta":7},"versions":{"4.17.21":{},"4.17.20":{}},"modified":"2026-01-01T00:00:00Z"}`)
		case r.URL.Path == "/lodash/4.17.21":
			_, _ = io.WriteString(w, `{"name":"lodash","version":"4.17.21"}`)
		case r.URL.Path == "/lodash/latest":
			_, _ = io.WriteString(w, `{"name":"lodash","version":"4.17.21"}`)
		case r.URL.Path == "/downloads/point/last-week/a":
			_, _ = io.WriteString(w, `{"package":"a","downloads":10,"start":"2026-01-01","end":"2026-01-07"}`)
		case r.URL.Path == "/downloads/point/last-week/a,b":
			_, _ = io.WriteString(w, `{"a":{"package":"a","downloads":10,"start":"2026-01-01","end":"2026-01-07"},"b":{"package":"b","downloads":20,"start":"2026-01-01","end":"2026-01-07"}}`)
		case r.URL.Path == "/downloads/point/last-week/@scope/pkg":
			_, _ = io.WriteString(w, `{"package":"@scope/pkg","downloads":30,"start":"2026-01-01","end":"2026-01-07"}`)
		case r.URL.Path == "/downloads/point/2026-01-01:2026-01-31/a,b":
			_, _ = io.WriteString(w, `{"a":{"package":"a","downloads":10,"start":"2026-01-01","end":"2026-01-31"},"b":{"package":"b","downloads":20,"start":"2026-01-01","end":"2026-01-31"}}`)
		case r.URL.Path == "/downloads/range/last-month/a":
			_, _ = io.WriteString(w, `{"package":"a","start":"2026-01-01","end":"2026-01-02","downloads":[{"day":"2026-01-01","downloads":3},{"day":"2026-01-02","downloads":4}]}`)
		case r.URL.Path == "/versions/a/last-week":
			_, _ = io.WriteString(w, `{"package":"a","downloads":{"1.0.0":5,"2.0.0":9}}`)
		default:
			t.Errorf("unexpected npm path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		}
	}))
	defer server.Close()

	executor := newNpmExecutor()
	executor.client, executor.baseURL, executor.downloadsURL = server.Client(), server.URL, server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_current_user", Credentials: `{"apiKey":"npm_secret"}`})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if out.(map[string]any)["username"] != "octocat" || authorization != "Bearer npm_secret" {
		t.Fatalf("get_current_user = %#v, authorization = %q", out, authorization)
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_current_user"})
	assertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.search_packages", Input: map[string]any{"text": "lodash", "size": 5, "from": 10}})
	if err != nil {
		t.Fatalf("search_packages: %v", err)
	}
	if out.(map[string]any)["total"] != float64(1) ||
		searchQuery.Get("text") != "lodash" || searchQuery.Get("size") != "5" || searchQuery.Get("from") != "10" {
		t.Fatalf("search = %#v, query = %v", out, searchQuery)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}})
	if err != nil {
		t.Fatalf("get_package: %v", err)
	}
	pkg := out.(map[string]any)
	if pkg["latestVersion"] != "4.17.21" || pkg["versionCount"] != 2 ||
		packageAccept != "application/vnd.npm.install-v1+json" {
		t.Fatalf("package = %#v, accept = %q", pkg, packageAccept)
	}
	if tags := pkg["distTags"].(map[string]string); tags["latest"] != "4.17.21" || len(tags) != 1 {
		t.Fatalf("distTags = %#v", tags)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_version", Input: map[string]any{"packageName": "lodash", "version": "4.17.21"}})
	if err != nil || out.(map[string]any)["version"] != "4.17.21" {
		t.Fatalf("get_package_version = %#v, %v", out, err)
	}
	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_version", Input: map[string]any{"packageName": "lodash"}}); err != nil {
		t.Fatalf("get_package_version latest: %v", err)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID: "npm.get_package_download_counts",
		Input:    map[string]any{"packageNames": []any{"a", "@scope/pkg", "a"}, "period": "last-week"},
	})
	if err != nil {
		t.Fatalf("get_package_download_counts: %v", err)
	}
	counts := out.(map[string]any)
	packages := counts["packages"].([]any)
	if counts["start"] != "2026-01-01" || len(packages) != 2 ||
		packages[0].(map[string]any)["packageName"] != "a" ||
		packages[1].(map[string]any)["downloads"] != 30 {
		t.Fatalf("download counts = %#v", counts)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID: "npm.get_package_download_counts",
		Input:    map[string]any{"packageNames": []any{"a", "b"}, "period": map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-31"}},
	})
	if err != nil || len(out.(map[string]any)["packages"].([]any)) != 2 {
		t.Fatalf("custom period counts = %#v, %v", out, err)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_download_trend", Input: map[string]any{"packageName": "a", "period": "last-month"}})
	if err != nil {
		t.Fatalf("get_package_download_trend: %v", err)
	}
	trend := out.(map[string]any)
	if trend["totalDownloads"] != 7 || len(trend["dailyDownloads"].([]any)) != 2 {
		t.Fatalf("trend = %#v", trend)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_version_download_counts", Input: map[string]any{"packageName": "a"}})
	if err != nil {
		t.Fatalf("get_version_download_counts: %v", err)
	}
	versions := out.(map[string]any)["versions"].([]any)
	if out.(map[string]any)["totalDownloads"] != 14 ||
		versions[0].(map[string]any)["version"] != "2.0.0" || versions[1].(map[string]any)["version"] != "1.0.0" {
		t.Fatalf("version downloads = %#v", out)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID: "npm.audit_package_versions",
		Input:    map[string]any{"packages": map[string]any{"lodash": []any{"4.17.21", "4.17.21"}, "other": []any{"v2.0.0-beta.1"}}},
	})
	if err != nil {
		t.Fatalf("audit_package_versions: %v", err)
	}
	audit := out.(map[string]any)
	summary := audit["summary"].(map[string]any)
	if auditMethod != http.MethodPost || summary["packageCount"] != 2 || summary["affectedPackageCount"] != 1 || summary["advisoryCount"] != 1 {
		t.Fatalf("audit = %#v, method = %q", audit, auditMethod)
	}
	if len(auditBody["lodash"]) != 1 || auditBody["lodash"][0] != "4.17.21" || auditBody["other"][0] != "v2.0.0-beta.1" {
		t.Fatalf("audit body = %#v", auditBody)
	}
	results := audit["packages"].([]any)
	advisory := results[0].(map[string]any)["advisories"].([]any)[0].(map[string]any)
	if advisory["severity"] != "high" || advisory["vulnerableVersions"] != "<4.17.21" ||
		advisory["cvss"].(map[string]any)["score"] != 7.4 ||
		len(advisory["cwe"].([]any)) != 1 {
		t.Fatalf("advisory = %#v", advisory)
	}
	if len(results[1].(map[string]any)["advisories"].([]any)) != 0 {
		t.Fatalf("other advisories = %#v", results[1])
	}

	if !strings.Contains(strings.Join(rawPaths, " "), "/downloads/point/last-week/%40scope%2Fpkg") {
		t.Fatalf("scoped package path was not encoded: %v", rawPaths)
	}
}

func TestNpmExecutorValidationAndErrors(t *testing.T) {
	overrides := map[string]npmStubResponse{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if override, ok := overrides[r.URL.Path]; ok {
			w.WriteHeader(override.status)
			_, _ = io.WriteString(w, override.body)
			return
		}
		switch {
		case r.URL.Path == "/lodash":
			_, _ = io.WriteString(w, `{"name":"lodash","dist-tags":{"latest":"1.0.0"},"versions":{},"modified":"now"}`)
		case r.URL.Path == "/downloads/point/last-week/a,b":
			_, _ = io.WriteString(w, `{"a":{"package":"a","downloads":1,"start":"1","end":"2"},"b":{"package":"b","downloads":2,"start":"1","end":"2"}}`)
		case r.URL.Path == "/downloads/range/last-week/a":
			_, _ = io.WriteString(w, `{"package":"a","start":"1","end":"2","downloads":[]}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer server.Close()

	executor := newNpmExecutor()
	executor.client, executor.baseURL, executor.downloadsURL = server.Client(), server.URL, server.URL
	ctx := context.Background()

	_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "npm.missing"})
	assertRuntimeCode(t, err, "action_not_found")

	for _, input := range []map[string]any{
		{"text": "x"},
		{"text": "lodash", "size": 0},
		{"text": "lodash", "from": -1},
		{"text": ""},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "npm.search_packages", Input: input})
		assertRuntimeCode(t, err, "invalid_input")
	}

	for _, input := range []map[string]any{
		{"packageNames": []any{}},
		{"packageNames": []any{"a"}, "period": "last-decade"},
		{"packageNames": []any{"a"}, "period": map[string]any{"startDate": "2026-02-01", "endDate": "2026-01-01"}},
		{"packageNames": []any{"a", "b"}, "period": map[string]any{"startDate": "2024-01-01", "endDate": "2026-01-01"}},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_download_counts", Input: input})
		assertRuntimeCode(t, err, "invalid_input")
	}

	for _, versions := range []any{
		[]any{},
		[]any{"latest"},
		[]any{"^4.0.0"},
		[]any{"1.2"},
		[]any{"1.0.0", "  "},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "npm.audit_package_versions", Input: map[string]any{"packages": map[string]any{"lodash": versions}}})
		assertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.audit_package_versions", Input: map[string]any{"packages": map[string]any{}}})
	assertRuntimeCode(t, err, "invalid_input")
	if !npmIsExactVersion("v1.2.3-beta.1+build.5") || npmIsExactVersion("1.2.3-01") || npmIsExactVersion("1.2.3.4") {
		t.Fatal("exact npm version validation diverged from upstream")
	}

	overrides["/-/v1/search"] = npmStubResponse{http.StatusTooManyRequests, `{"message":"slow down"}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.search_packages", Input: map[string]any{"text": "lodash"}})
	assertRuntimeCode(t, err, "rate_limited")

	overrides["/-/whoami"] = npmStubResponse{http.StatusUnauthorized, `{"message":"bad token"}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_current_user", Credentials: `{"apiKey":"bad"}`})
	assertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{http.StatusInternalServerError, `{"message":"boom"}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}})
	assertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{http.StatusNotFound, `{"error":"missing"}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}})
	assertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{http.StatusOK, "not json"}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}})
	assertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{http.StatusOK, `{"name":"lodash","dist-tags":{},"versions":{},"modified":"now"}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}})
	assertRuntimeCode(t, err, "provider_error")

	delete(overrides, "/lodash")
	overrides["/lodash/latest"] = npmStubResponse{http.StatusOK, `[]`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_version", Input: map[string]any{"packageName": "lodash"}})
	assertRuntimeCode(t, err, "provider_error")

	overrides["/downloads/point/last-week/a,b"] = npmStubResponse{http.StatusOK, `{"a":null,"b":{"package":"b","downloads":2,"start":"1","end":"2"}}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_download_counts", Input: map[string]any{"packageNames": []any{"a", "b"}, "period": "last-week"}})
	assertRuntimeCode(t, err, "provider_error")

	overrides["/downloads/point/last-week/a,b"] = npmStubResponse{http.StatusOK, `{"a":{"package":"a","downloads":1,"start":"1","end":"2"},"b":{"package":"b","downloads":2,"start":"1","end":"3"}}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_download_counts", Input: map[string]any{"packageNames": []any{"a", "b"}, "period": "last-week"}})
	assertRuntimeCode(t, err, "provider_error")

	delete(overrides, "/downloads/point/last-week/a,b")
	overrides["/downloads/range/last-week/a"] = npmStubResponse{http.StatusOK, `{"package":"b","start":"1","end":"2","downloads":[]}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_package_download_trend", Input: map[string]any{"packageName": "a", "period": "last-week"}})
	assertRuntimeCode(t, err, "provider_error")

	overrides["/versions/a/last-week"] = npmStubResponse{http.StatusOK, `{"package":"a","downloads":{"1.0.0":-1}}`}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "npm.get_version_download_counts", Input: map[string]any{"packageName": "a"}})
	assertRuntimeCode(t, err, "provider_error")
}

const clinicalTrialsStudyJSON = `{
	"protocolSection": {
		"identificationModule": {"nctId": "NCT04280705", "briefTitle": "A study", "officialTitle": "Official title", "nctIdAliases": ["NCT00000002"]},
		"statusModule": {"overallStatus": "RECRUITING"},
		"designModule": {"studyType": "INTERVENTIONAL", "phases": ["PHASE2"]},
		"conditionsModule": {"conditions": ["COVID-19"]},
		"armsInterventionsModule": {"interventions": [{"name": "Drug", "type": "DRUG"}]},
		"sponsorCollaboratorsModule": {"leadSponsor": {"name": "Sponsor"}},
		"eligibilityModule": {"eligibilityCriteria": "Adults", "healthyVolunteers": true, "sex": "ALL", "genderBased": false, "genderDescription": "All", "minimumAge": "18 Years", "maximumAge": "99 Years", "stdAges": ["ADULT", "OLDER_ADULT"], "studyPopulation": "Population", "samplingMethod": "Probability Sample"},
		"contactsLocationsModule": {
			"centralContacts": [{"name": "Central", "role": "CONTACT", "phone": "555", "phoneExt": "1", "email": "central@example.com"}],
			"overallOfficials": [{"name": "Official", "affiliation": "Affiliation", "role": "PRINCIPAL_INVESTIGATOR"}],
			"locations": [{"facility": "Clinic", "status": "RECRUITING", "city": "Taipei", "state": "TPE", "zip": "100", "country": "Taiwan", "contacts": [{"name": "Site", "phone": "666"}], "geoPoint": {"lat": 25.03, "lon": 121.56}}]
		}
	},
	"hasResults": true,
	"resultsSection": {"participantFlowModule": {"groups": []}},
	"documentSection": {"largeDocumentModule": {"noSap": true, "largeDocs": [{"typeAbbrev": "P", "label": "Protocol", "date": "2024-01-01", "uploadDate": "2024-02-01", "filename": "protocol.pdf", "size": 1024, "hasProtocol": true, "hasSap": false, "hasIcf": true}]}}
}`

func TestClinicalTrialsGovExecutorActions(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case r.URL.Path == "/api/v2/studies" && r.URL.Query().Get("filter.ids") != "":
			ids := strings.Split(r.URL.Query().Get("filter.ids"), "|")
			studies := make([]string, 0, len(ids))
			for _, id := range ids {
				if id == "NCT00000003" {
					continue
				}
				canonical := id
				if id == "NCT00000002" {
					canonical = "NCT04280705"
				}
				studies = append(studies, `{"protocolSection":{"identificationModule":{"nctId":"`+canonical+`","briefTitle":"Batch","nctIdAliases":["NCT00000002"]},"statusModule":{"overallStatus":"RECRUITING"}},"hasResults":false}`)
			}
			_, _ = io.WriteString(w, `{"studies":[`+strings.Join(studies, ",")+`]}`)
		case r.URL.Path == "/api/v2/studies":
			_, _ = io.WriteString(w, `{"studies":[`+clinicalTrialsStudyJSON+`],"totalCount":1,"nextPageToken":"abc"}`)
		case r.URL.Path == "/api/v2/studies/NCT99999999":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"not found"}`)
		case strings.HasPrefix(r.URL.Path, "/api/v2/studies/NCT"):
			_, _ = io.WriteString(w, clinicalTrialsStudyJSON)
		case r.URL.Path == "/api/v2/studies/metadata":
			_, _ = io.WriteString(w, `[{"name":"NCTId","piece":"IdentificationModule"},{"name":"BriefTitle","piece":"IdentificationModule"}]`)
		case r.URL.Path == "/api/v2/studies/search-areas":
			_, _ = io.WriteString(w, `[{"name":"ConditionSearch","parts":["Conditions"]}]`)
		case r.URL.Path == "/api/v2/studies/enums":
			_, _ = io.WriteString(w, `[{"type":"Status","pieces":["OverallStatus"],"values":[{"value":"Recruiting","legacyValue":"RECRUITING","exceptions":{"one":true}},{"value":"Completed","legacyValue":"COMPLETED"}]}]`)
		case r.URL.Path == "/api/v2/stats/size":
			_, _ = io.WriteString(w, `{"totalStudies":500000,"recruitingStudies":50000}`)
		case r.URL.Path == "/api/v2/stats/field/values":
			_, _ = io.WriteString(w, `[{"field":"Phase","pieces":["Phase"],"topValues":[{"value":"PHASE2","studiesCount":10}]}]`)
		case r.URL.Path == "/api/v2/stats/field/sizes":
			_, _ = io.WriteString(w, `[{"field":"Condition","maxSize":20}]`)
		case r.URL.Path == "/api/v2/version":
			_, _ = io.WriteString(w, `{"apiVersion":"2.0.4","dataTimestamp":"2026-01-01T00:00:00"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	executor := newClinicalTrialsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v2"
	ctx := context.Background()
	execute := func(t *testing.T, action string, input map[string]any) any {
		t.Helper()
		out, err := executor.Execute(ctx, ExecuteRequest{ActionID: action, Input: input})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	t.Run("search_studies", func(t *testing.T) {
		out := execute(t, "clinicaltrials_gov.search_studies", map[string]any{
			"conditionQuery":  "cancer",
			"overallStatuses": []any{"RECRUITING"},
			"fields":          []any{"Phase"},
			"sort":            []any{map[string]any{"field": "Phase", "direction": "desc"}},
			"countTotal":      true,
			"pageSize":        25,
			"markupFormat":    "markdown",
			"geo":             map[string]any{"latitude": 1.5, "longitude": -2, "distance": 10},
		})
		record := out.(map[string]any)
		studies := record["studies"].([]map[string]any)
		if len(studies) != 1 || studies[0]["nctId"] != "NCT04280705" || studies[0]["studyUrl"] != "https://clinicaltrials.gov/study/NCT04280705" {
			t.Fatalf("studies = %#v", studies)
		}
		if studies[0]["officialTitle"] != "Official title" || studies[0]["hasResults"] != true {
			t.Fatalf("study = %#v", studies[0])
		}
		if record["count"] != 1 || record["totalCount"] != 1 || record["nextPageToken"] != "abc" {
			t.Fatalf("record = %#v", record)
		}
		last := requests[len(requests)-1]
		for _, fragment := range []string{"query.cond=cancer", "filter.overallStatus=RECRUITING", "fields=", "Phase", "sort=Phase%3Adesc", "countTotal=true", "pageSize=25", "markupFormat=markdown", "filter.geo=distance%281.5%2C-2%2C10km%29"} {
			if !strings.Contains(last, fragment) {
				t.Fatalf("request %s missing %s", last, fragment)
			}
		}
	})

	t.Run("get_study", func(t *testing.T) {
		record := execute(t, "clinicaltrials_gov.get_study", map[string]any{"nctId": "nct04280705"}).(map[string]any)
		if record["found"] != true || record["study"].(map[string]any)["nctId"] != "NCT04280705" {
			t.Fatalf("record = %#v", record)
		}
		missing := execute(t, "clinicaltrials_gov.get_study", map[string]any{"nctId": "NCT99999999"}).(map[string]any)
		if missing["found"] != false || missing["study"] != nil {
			t.Fatalf("missing = %#v", missing)
		}
	})

	t.Run("get_studies_by_nct_ids", func(t *testing.T) {
		record := execute(t, "clinicaltrials_gov.get_studies_by_nct_ids", map[string]any{
			"nctIds": []any{"NCT04280705", "nct00000002", "NCT00000003"},
		}).(map[string]any)
		found := record["foundNctIds"].([]string)
		notFound := record["notFoundNctIds"].([]string)
		if len(found) != 1 || found[0] != "NCT04280705" || len(notFound) != 1 || notFound[0] != "NCT00000003" || record["count"] != 1 {
			t.Fatalf("record = %#v", record)
		}
		last := requests[len(requests)-1]
		if !strings.Contains(last, "NCTIdAlias") || !strings.Contains(last, "pageSize=3") {
			t.Fatalf("request = %s", last)
		}
	})

	t.Run("study_views", func(t *testing.T) {
		eligibility := execute(t, "clinicaltrials_gov.get_study_eligibility", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		details := eligibility["eligibility"].(map[string]any)
		if details["criteria"] != "Adults" || details["healthyVolunteers"] != true || len(details["standardAges"].([]string)) != 2 {
			t.Fatalf("eligibility = %#v", eligibility)
		}

		locations := execute(t, "clinicaltrials_gov.get_study_locations", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		location := locations["locations"].([]map[string]any)[0]
		if location["facility"] != "Clinic" || location["postalCode"] != "100" || location["geoPoint"].(map[string]any)["latitude"] != 25.03 {
			t.Fatalf("locations = %#v", locations)
		}
		if len(locations["centralContacts"].([]map[string]any)) != 1 || locations["centralContacts"].([]map[string]any)[0]["phoneExtension"] != "1" {
			t.Fatalf("central contacts = %#v", locations["centralContacts"])
		}

		results := execute(t, "clinicaltrials_gov.get_study_results", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		if results["hasResults"] != true || results["results"] == nil {
			t.Fatalf("results = %#v", results)
		}

		documents := execute(t, "clinicaltrials_gov.get_study_documents", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		document := documents["documents"].([]map[string]any)[0]
		if documents["noStatisticalAnalysisPlan"] != true || document["sizeBytes"] != 1024 || document["hasStatisticalAnalysisPlan"] != false {
			t.Fatalf("documents = %#v", documents)
		}
	})

	t.Run("metadata_and_reference", func(t *testing.T) {
		metadata := execute(t, "clinicaltrials_gov.get_study_metadata", map[string]any{"includeIndexedOnly": true, "includeHistoricOnly": false}).(map[string]any)
		if metadata["count"] != 2 || len(metadata["fields"].([]map[string]any)) != 2 {
			t.Fatalf("metadata = %#v", metadata)
		}
		last := requests[len(requests)-1]
		if !strings.Contains(last, "includeIndexedOnly=true") || !strings.Contains(last, "includeHistoricOnly=false") {
			t.Fatalf("request = %s", last)
		}

		areas := execute(t, "clinicaltrials_gov.list_search_areas", nil).(map[string]any)
		if areas["count"] != 1 {
			t.Fatalf("areas = %#v", areas)
		}

		enums := execute(t, "clinicaltrials_gov.list_enums", nil).(map[string]any)
		values := enums["enums"].([]map[string]any)[0]["values"].([]map[string]any)
		if enums["count"] != 1 || values[0]["legacyValue"] != "RECRUITING" || values[0]["exceptions"] == nil || values[1]["exceptions"] != nil {
			t.Fatalf("enums = %#v", enums)
		}

		size := execute(t, "clinicaltrials_gov.get_registry_size_statistics", nil).(map[string]any)
		if size["totalStudies"] != float64(500000) {
			t.Fatalf("size = %#v", size)
		}

		valuesStats := execute(t, "clinicaltrials_gov.get_field_value_statistics", map[string]any{"types": []any{"ENUM"}, "fields": []any{"Phase"}}).(map[string]any)
		if valuesStats["count"] != 1 {
			t.Fatalf("value statistics = %#v", valuesStats)
		}
		last = requests[len(requests)-1]
		if !strings.Contains(last, "types=ENUM") || !strings.Contains(last, "fields=Phase") {
			t.Fatalf("request = %s", last)
		}

		sizes := execute(t, "clinicaltrials_gov.get_list_field_size_statistics", map[string]any{"fields": []any{"Condition"}}).(map[string]any)
		if sizes["count"] != 1 {
			t.Fatalf("size statistics = %#v", sizes)
		}

		version := execute(t, "clinicaltrials_gov.get_api_version", nil).(map[string]any)
		if version["apiVersion"] != "2.0.4" || version["dataTimestamp"] != "2026-01-01T00:00:00" {
			t.Fatalf("version = %#v", version)
		}
	})
}

func TestClinicalTrialsGovExecutorErrorsAndBoundaries(t *testing.T) {
	redirectQuery := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/version":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		case "/api/v2/stats/size":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"message":"boom"}`)
		case "/api/v2/stats/field/sizes":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"no"}`)
		case "/api/v2/studies/enums":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		case "/api/v2/studies/NCT11111111":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad id"}`)
		case "/api/v2/studies/NCT22222222":
			w.Header().Set("Location", "/api/v2/studies/NCT04280705?pageSize=5")
			w.WriteHeader(http.StatusFound)
		case "/api/v2/studies/NCT04280705":
			redirectQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"protocolSection":{"identificationModule":{"nctId":"NCT04280705","briefTitle":"Redirected"},"statusModule":{}},"hasResults":false}`)
		case "/api/v2/studies/NCT33333333":
			w.Header().Set("Location", "https://example.com/api/v2/studies/1")
			w.WriteHeader(http.StatusFound)
		case "/api/v2/studies/NCT44444444":
			w.Header().Set("Location", "/api/v2/studies/NCT44444444")
			w.WriteHeader(http.StatusFound)
		case "/api/v2/studies/NCT55555555":
			_, _ = io.WriteString(w, `[]`)
		case "/api/v2/studies/NCT66666666":
			w.WriteHeader(http.StatusOK)
		case "/api/v2/studies/NCT77777777":
			_, _ = io.WriteString(w, `not json`)
		case "/api/v2/studies":
			_, _ = io.WriteString(w, `{"studies":"nope"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	executor := newClinicalTrialsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v2"
	ctx := context.Background()
	run := func(action string, input map[string]any) (any, error) {
		return executor.Execute(ctx, ExecuteRequest{ActionID: action, Input: input})
	}

	_, err := run("clinicaltrials_gov.missing", nil)
	assertRuntimeCode(t, err, "action_not_found")

	_, err = run("clinicaltrials_gov.get_study", map[string]any{"nctId": "abc"})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = run("clinicaltrials_gov.get_api_version", nil)
	assertRuntimeCode(t, err, "rate_limited")

	_, err = run("clinicaltrials_gov.get_registry_size_statistics", nil)
	assertRuntimeCode(t, err, "provider_error")

	_, err = run("clinicaltrials_gov.get_list_field_size_statistics", nil)
	assertRuntimeCode(t, err, "provider_error")

	_, err = run("clinicaltrials_gov.list_enums", nil)
	assertRuntimeCode(t, err, "invalid_input")

	_, err = run("clinicaltrials_gov.get_study", map[string]any{"nctId": "NCT11111111"})
	assertRuntimeCode(t, err, "invalid_input")

	out, err := run("clinicaltrials_gov.get_study", map[string]any{"nctId": "NCT22222222"})
	if err != nil {
		t.Fatalf("redirected get_study: %v", err)
	}
	if out.(map[string]any)["study"].(map[string]any)["briefTitle"] != "Redirected" {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(redirectQuery, "pageSize=5") || !strings.Contains(redirectQuery, "fields=") {
		t.Fatalf("redirect query was not merged: %s", redirectQuery)
	}

	for _, nctID := range []string{"NCT33333333", "NCT44444444", "NCT55555555", "NCT66666666", "NCT77777777"} {
		_, err = run("clinicaltrials_gov.get_study", map[string]any{"nctId": nctID})
		assertRuntimeCode(t, err, "provider_error")
	}

	_, err = run("clinicaltrials_gov.search_studies", nil)
	assertRuntimeCode(t, err, "provider_error")

	_, err = run("clinicaltrials_gov.search_studies", map[string]any{"nctIds": []any{"NCT04280705"}, "idQuery": "NCT04280705"})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = run("clinicaltrials_gov.search_studies", map[string]any{"conditionQuery": strings.Repeat("a", 8000)})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = run("clinicaltrials_gov.get_study", map[string]any{"nctId": "NCT04280705", "markupFormat": "bogus"})
	assertRuntimeCode(t, err, "invalid_input")

	_, err = run("clinicaltrials_gov.get_studies_by_nct_ids", map[string]any{"nctIds": []any{"bad"}})
	assertRuntimeCode(t, err, "invalid_input")
}

type crossrefRequest struct {
	path   string
	query  url.Values
	accept string
	apiKey string
}

func TestCrossrefExecutorActions(t *testing.T) {
	requests := []crossrefRequest{}
	failStatus := 0
	failBody := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, crossrefRequest{
			path:   r.URL.Path,
			query:  r.URL.Query(),
			accept: r.Header.Get("accept"),
			apiKey: r.Header.Get("Crossref-Plus-API-Token"),
		})
		if failStatus != 0 {
			w.WriteHeader(failStatus)
			_, _ = io.WriteString(w, failBody)
			return
		}

		switch r.URL.Path {
		case "/works/10.1000/abc":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"DOI":"10.1000/ABC","title":["A title"],"subtitle":["A subtitle"],"type":"journal-article","publisher":"ACME","container-title":["Journal"],"published":{"date-parts":[[2024,2,3]]},"URL":"https://example.org","abstract":"An abstract","author":[{"given":"Ada","family":"Lovelace","ORCID":"https://orcid.org/0000","sequence":"first"},{"name":"ACME"}],"references-count":4,"reference-count":9,"is-referenced-by-count":7,"score":1.5}}`)
		case "/works/10.1000/abc/agency":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"agency":{"id":"crossref","label":"Crossref"}}}`)
		case "/works/10.1000/abc/transform":
			w.Header().Set("Content-Type", "text/x-bibliography; charset=utf-8")
			_, _ = io.WriteString(w, `@article{key, title={A title}}`)
		case "/works":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"total-results":2,"items":[{"DOI":"10.1/one","title":["One"]},{"DOI":"10.1/two","title":["Two"]}],"next-cursor":"upstream-next","facets":{"type-name":{"journal-article":2}}}}`)
		case "/journals/1234-5678/works":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"total-results":1,"items":[{"DOI":"10.1/scoped"}]}}`)
		case "/members/1":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"id":1,"primary-name":"Member One","counts":{"total-dois":12}}}`)
		case "/journals":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"total-results":1,"items":[{"id":"1234-5678","title":"Journal One"}]}}`)
		case "/styles":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"total-results":2,"items":["apa","ieee"]}}`)
		case "/locales":
			_, _ = io.WriteString(w, `{"status":"ok","message":{"total-results":1,"items":["en-US"]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := newCrossrefExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	execute := func(action string, input map[string]any) any {
		t.Helper()
		out, err := executor.Execute(ctx, ExecuteRequest{ActionID: action, Input: input})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	workOut := execute("crossref.get_work", map[string]any{"doi": "https://doi.org/10.1000%2Fabc", "mailto": " dev@example.com "}).(map[string]any)
	if requests[len(requests)-1].path != "/works/10.1000/abc" {
		t.Fatalf("get_work path = %s", requests[len(requests)-1].path)
	}
	if requests[len(requests)-1].query.Get("mailto") != "dev@example.com" {
		t.Fatalf("get_work mailto = %q", requests[len(requests)-1].query.Get("mailto"))
	}
	work := workOut["work"].(map[string]any)
	if work["doi"] != "10.1000/ABC" || work["title"] != "A title" || work["publishedAt"] != "2024-02-03" || work["referenceCount"] != 4 || work["citedByCount"] != 7 || work["score"] != 1.5 {
		t.Fatalf("work = %#v", work)
	}
	if authors := work["authors"].([]any); len(authors) != 2 {
		t.Fatalf("authors = %#v", authors)
	}

	agencyOut := execute("crossref.get_work_agency", map[string]any{"doi": "doi:10.1000/abc"}).(map[string]any)
	agency := agencyOut["agency"].(map[string]any)
	if agencyOut["doi"] != "10.1000/abc" || agency["id"] != "crossref" || agency["label"] != "Crossref" {
		t.Fatalf("agency = %#v", agencyOut)
	}

	listOut := execute("crossref.list_works", map[string]any{"query": "go", "queryTitle": "titles", "rows": float64(5), "offset": float64(2), "mailto": "dev@example.com"}).(map[string]any)
	listQuery := requests[len(requests)-1].query
	if listQuery.Get("query") != "go" || listQuery.Get("query.title") != "titles" || listQuery.Get("rows") != "5" || listQuery.Get("offset") != "2" {
		t.Fatalf("list_works query = %v", listQuery)
	}
	meta := listOut["meta"].(map[string]any)
	if meta["nextCursor"] != nil || meta["returnedCount"] != 2 || meta["totalResults"] != 2 {
		t.Fatalf("list meta = %#v", meta)
	}
	if facets := listOut["facets"].(map[string]any); facets["type-name"] == nil {
		t.Fatalf("facets = %#v", facets)
	}

	execute("crossref.match_reference", map[string]any{"reference": "Lovelace 2024"})
	matchQuery := requests[len(requests)-1].query
	if matchQuery.Get("query.bibliographic") != "Lovelace 2024" || matchQuery.Get("sort") != "score" || matchQuery.Get("order") != "desc" || matchQuery.Get("rows") != "5" {
		t.Fatalf("match_reference query = %v", matchQuery)
	}

	execute("crossref.list_scoped_works", map[string]any{"scope": "journal", "id": "1234-5678", "query": "scoped"})
	if requests[len(requests)-1].path != "/journals/1234-5678/works" || requests[len(requests)-1].query.Get("query") != "scoped" {
		t.Fatalf("list_scoped_works request = %#v", requests[len(requests)-1])
	}

	resourceOut := execute("crossref.get_resource", map[string]any{"resourceType": "member", "id": "1"}).(map[string]any)
	resource := resourceOut["resource"].(map[string]any)
	if resource["id"] != "1" || resource["displayName"] != "Member One" || resource["workCount"] != 12 {
		t.Fatalf("resource = %#v", resource)
	}

	resourcesOut := execute("crossref.list_resources", map[string]any{"collection": "journals", "query": "journal"}).(map[string]any)
	if list := resourcesOut["resources"].([]any); len(list) != 1 {
		t.Fatalf("resources = %#v", resourcesOut)
	}

	exportOut := execute("crossref.export_work_citation", map[string]any{"doi": "10.1000/abc", "format": "formatted", "style": "apa", "locale": "en-US"}).(map[string]any)
	if exportOut["content"] != "@article{key, title={A title}}" || exportOut["format"] != "formatted" || exportOut["contentType"] != "text/x-bibliography; charset=utf-8" {
		t.Fatalf("export = %#v", exportOut)
	}
	if accept := requests[len(requests)-1].accept; accept != "text/x-bibliography; style=apa; locale=en-US" {
		t.Fatalf("export accept = %q", accept)
	}

	stylesOut := execute("crossref.list_citation_styles", nil).(map[string]any)
	if stylesOut["totalResults"] != 2 || len(stylesOut["items"].([]string)) != 2 {
		t.Fatalf("styles = %#v", stylesOut)
	}
	localesOut := execute("crossref.list_citation_locales", map[string]any{"mailto": "dev@example.com"}).(map[string]any)
	if localesOut["totalResults"] != 1 {
		t.Fatalf("locales = %#v", localesOut)
	}

	// The Metadata Plus key is optional and forwarded as a bearer token.
	if _, err := executor.Execute(ctx, ExecuteRequest{
		ActionID:    "crossref.get_work",
		Input:       map[string]any{"doi": "10.1000/abc"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("get_work with key: %v", err)
	}
	if got := requests[len(requests)-1].apiKey; got != "Bearer secret" {
		t.Fatalf("Crossref-Plus-API-Token = %q", got)
	}

	_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.get_work", Input: map[string]any{"doi": "10.1000/abc"}, Credentials: "not-json"})
	assertRuntimeCode(t, err, "connection_credential_invalid")

	for _, input := range []map[string]any{
		{},
		{"doi": "https://doi.org/10.1000/%zz"},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.get_work", Input: input})
		assertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.export_work_citation", Input: map[string]any{"doi": "10.1000/abc", "style": "apa"}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.export_work_citation", Input: map[string]any{"doi": "10.1000/abc", "format": "unknown"}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.get_resource", Input: map[string]any{"resourceType": "banana", "id": "1"}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_resources", Input: map[string]any{"collection": "banana"}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.missing"})
	assertRuntimeCode(t, err, "action_not_found")

	// Rate limiting is preserved; other auth and server failures are provider errors.
	for _, failure := range []struct {
		status int
		body   string
		code   string
		http   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusForbidden, `{"message":"blocked"}`, "provider_error", http.StatusBadGateway},
		{http.StatusUnauthorized, `{"message":"unauthorized"}`, "provider_error", http.StatusBadGateway},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusNotFound},
	} {
		failStatus, failBody = failure.status, failure.body
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.get_work", Input: map[string]any{"doi": "10.1000/abc"}})
		var runtimeError *RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != failure.code || runtimeError.Status != failure.http {
			t.Fatalf("status %d error = %#v", failure.status, err)
		}
	}
	failStatus, failBody = http.StatusOK, `{"status":"failed","message":"bad envelope"}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.get_work", Input: map[string]any{"doi": "10.1000/abc"}})
	assertRuntimeCode(t, err, "provider_error")
	failStatus, failBody = http.StatusOK, `{"status":"ok","message":"not an object"}`
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.get_work", Input: map[string]any{"doi": "10.1000/abc"}})
	assertRuntimeCode(t, err, "provider_error")
}

func TestCrossrefCursorEnvelope(t *testing.T) {
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()

	lastCursor := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastCursor = r.URL.Query().Get("cursor")
		_, _ = io.WriteString(w, `{"status":"ok","message":{"total-results":5,"items":[{"DOI":"10.1/one"}],"next-cursor":"upstream-next"}}`)
	}))
	defer server.Close()

	executor := newCrossrefExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	input := map[string]any{"query": "go", "rows": float64(5), "cursor": "*"}
	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_works", Input: input})
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if lastCursor != "*" {
		t.Fatalf("first page cursor = %q", lastCursor)
	}
	nextCursor, _ := out.(map[string]any)["meta"].(map[string]any)["nextCursor"].(string)
	if !strings.HasPrefix(nextCursor, crossrefCursorPrefix) {
		t.Fatalf("nextCursor = %q", nextCursor)
	}

	input = map[string]any{"query": "go", "rows": float64(5), "cursor": nextCursor}
	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_works", Input: input}); err != nil {
		t.Fatalf("second page: %v", err)
	}
	if lastCursor != "upstream-next" {
		t.Fatalf("second page cursor = %q", lastCursor)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_works", Input: map[string]any{"query": "other", "rows": float64(5), "cursor": nextCursor}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_works", Input: map[string]any{"query": "go", "rows": float64(5), "cursor": nextCursor + "x"}})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_works", Input: map[string]any{"query": "go", "cursor": "garbage"}})
	assertRuntimeCode(t, err, "invalid_input")

	// list_changed_works defaults to the indexed source, 100 rows and the first cursor page.
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_changed_works", Input: map[string]any{"fromDate": "2024-01-01", "untilDate": "2024-01-02T12"}})
	if err != nil {
		t.Fatalf("list_changed_works: %v", err)
	}
	if lastCursor != "*" {
		t.Fatalf("changed works first cursor = %q", lastCursor)
	}
	if cursor, _ := out.(map[string]any)["meta"].(map[string]any)["nextCursor"].(string); !strings.HasPrefix(cursor, crossrefCursorPrefix) {
		t.Fatalf("changed works nextCursor = %q", cursor)
	}

	for _, input := range []map[string]any{
		{"fromDate": "2024-13", "untilDate": "2024-01-02"},
		{"fromDate": "2024-01-02", "untilDate": "2024-01-01"},
		{"fromDate": "2024-01-01", "untilDate": "2024-01-02", "changeSource": "unknown"},
		{"fromDate": "2024-01-01", "untilDate": "2024-01-02", "workType": "bad,type"},
	} {
		_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "crossref.list_changed_works", Input: input})
		assertRuntimeCode(t, err, "invalid_input")
	}
}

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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	}))
	t.Cleanup(server.Close)

	harness.executor = newEuropePMCExecutor()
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

	out, err := h.executor.Execute(context.Background(), ExecuteRequest{ActionID: action, Input: input})
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}

	return out
}

func TestEuropePMCExecutorPublicationActions(t *testing.T) {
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
	if publication["citedByCount"] != 7 || publication["isOpenAccess"] != true || publication["hasFullText"] != false || publication["hasReferences"] != true {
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
	if publication := got["publication"].(map[string]any); publication["hasFullText"] != true || publication["isOpenAccess"] != false {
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
	if reference := related["references"].([]any)[0].(map[string]any); reference["matched"] != true || reference["publicationYear"] != 2001 {
		t.Fatalf("reference = %#v", reference)
	}

	h.respond("/rest/MED/123/citations", http.StatusOK, `{"version": "6.9", "hitCount": "0", "citationList": {"citation": []}}`)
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
	if h.lastQuery.Get("tags") != "a,b" || h.lastQuery.Get("sectionLimit") != "5" || h.lastQuery.Get("category") != "ACCESSION" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	const xml = `<article><p>café</p></article>`
	h.responses["/rest/PMC1/fullTextXML"] = europePmcTestResponse{Status: http.StatusOK, Body: xml, ContentType: "application/xml; charset=utf-8"}
	fullText := h.execute(t, "europe_pmc.get_full_text_xml", map[string]any{"pmcid": "PMC1"}).(map[string]any)
	if fullText["xml"] != xml || fullText["contentLength"] != 30 || fullText["contentType"] != "application/xml; charset=utf-8" {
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
	if len(sentIds) != 2 || sentIds[0].(map[string]any)["src"] != "MED" || sentIds[1].(map[string]any)["extId"] != "P1" {
		t.Fatalf("sent = %#v", sent)
	}
	if status["metrics"].(map[string]any)["total"] != "2" {
		t.Fatalf("metrics = %#v", status["metrics"])
	}
	update := status["updates"].([]any)[0].(map[string]any)
	if update["externalId"] != "123" || len(update["statusUpdates"].([]string)) != 2 || len(update["links"].([]map[string]any)) != 1 {
		t.Fatalf("update = %#v", update)
	}
}

func TestEuropePMCExecutorAnnotationActions(t *testing.T) {
	h := newEuropePmcTestHarness(t)

	h.respond("/annotations/annotationsByArticleIds", http.StatusOK, `[{
		"source": "MED", "extId": "1", "pmcid": "PMC1", "fullTextIdList": ["PMC1"],
		"annotations": [{"id": "a1", "type": "Gene", "subType": "disease", "tags": [{"name": "BRCA1", "uri": "http://x"}]}]
	}]`)
	out := h.execute(t, "europe_pmc.get_annotations_by_articles", map[string]any{
		"articles":  []any{map[string]any{"source": "MED", "id": "1"}, map[string]any{"source": "PMC", "id": "2"}},
		"types":     []any{"Gene"},
		"providers": []any{"Europe PMC"},
	})
	article := out.(map[string]any)["articles"].([]any)[0].(map[string]any)
	if article["externalId"] != "1" || article["pmcid"] != "PMC1" || len(article["fullTextIds"].([]string)) != 1 {
		t.Fatalf("article = %#v", article)
	}
	annotation := article["annotations"].([]any)[0].(map[string]any)
	if annotation["subtype"] != "disease" {
		t.Fatalf("annotation = %#v", annotation)
	}
	if tag := annotation["tags"].([]map[string]any)[0]; tag["name"] != "BRCA1" || tag["uri"] != "http://x" {
		t.Fatalf("tag = %#v", tag)
	}
	if ids := h.lastQuery["articleIds"]; len(ids) != 2 || ids[0] != "MED:1" || ids[1] != "PMC:2" {
		t.Fatalf("articleIds = %#v", ids)
	}
	if h.lastQuery["type"][0] != "Gene" || h.lastQuery["provider"][0] != "Europe PMC" || h.lastQuery.Get("format") != "JSON" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	h.respond("/annotations/annotationsByEntity", http.StatusOK, `{
		"cursorMark": 3, "nextCursorMark": "4",
		"articles": [{"source": "MED", "extId": "1", "annotations": []}]
	}`)
	result := h.execute(t, "europe_pmc.search_annotations_by_entity", map[string]any{
		"entity": "BRCA1", "cursorMark": float64(3), "pageSize": float64(10),
	}).(map[string]any)
	if result["cursorMark"] != float64(3) || result["nextCursorMark"] != float64(4) || len(result["articles"].([]any)) != 1 {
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
	if h.lastQuery.Get("firstEntity") != "A" || h.lastQuery.Get("secondEntity") != "B" || h.lastQuery.Get("filter") != "0" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	h.respond("/annotations/annotationsByProvider", http.StatusOK, `{}`)
	h.execute(t, "europe_pmc.search_annotations_by_provider", map[string]any{"provider": "Europe PMC"})
	if h.lastQuery.Get("provider") != "Europe PMC" {
		t.Fatalf("query = %v", h.lastQuery)
	}

	_, err := h.executor.Execute(context.Background(), ExecuteRequest{
		ActionID: "europe_pmc.search_annotations_by_section_or_type", Input: map[string]any{},
	})
	assertRuntimeCode(t, err, "invalid_input")

	h.respond("/annotations/annotationsBySectionAndOrType", http.StatusOK, `{}`)
	h.execute(t, "europe_pmc.search_annotations_by_section_or_type", map[string]any{
		"type": "Gene", "subtype": "disease", "section": "INTRO",
	})
	if h.lastQuery.Get("type") != "Gene" || h.lastQuery.Get("subType") != "disease" || h.lastQuery.Get("section") != "INTRO" {
		t.Fatalf("query = %v", h.lastQuery)
	}
}

func TestEuropePMCExecutorGrantAction(t *testing.T) {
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
	if out["hitCount"] != 2 || out["query"] != "malaria" || out["resultType"] != "core" || out["page"] != 3 {
		t.Fatalf("grant page = %#v", out)
	}
	grant := out["grants"].([]any)[0].(map[string]any)
	if grant["amount"] != 1000.5 || grant["currency"] != "GBP" || grant["funderName"] != "Wellcome" {
		t.Fatalf("grant = %#v", grant)
	}
	if len(grant["categories"].([]string)) != 2 || grant["abstracts"].([]map[string]any)[0]["text"] != "abstract" {
		t.Fatalf("grant detail = %#v", grant)
	}
	if investigator := grant["investigators"].([]map[string]any)[0]; investigator["orcid"] != "0000-1" || investigator["familyName"] != "Smith" {
		t.Fatalf("investigator = %#v", investigator)
	}
	if institution := grant["institutions"].([]map[string]any)[0]; institution["rorId"] != "r1" {
		t.Fatalf("institution = %#v", institution)
	}
}

func TestEuropePMCExecutorErrorMapping(t *testing.T) {
	h := newEuropePmcTestHarness(t)
	ctx := context.Background()

	_, err := h.executor.Execute(ctx, ExecuteRequest{ActionID: "europe_pmc.missing"})
	assertRuntimeCode(t, err, "action_not_found")

	_, err = h.executor.Execute(ctx, ExecuteRequest{ActionID: "europe_pmc.search_publications", Input: map[string]any{}})
	assertRuntimeCode(t, err, "invalid_input")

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
		_, err = h.executor.Execute(ctx, ExecuteRequest{ActionID: "europe_pmc.search_publications", Input: map[string]any{"query": "x"}})
		assertRuntimeCode(t, err, testCase.code)
		if testCase.status == http.StatusUnauthorized {
			var runtimeError *RuntimeError
			if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway || runtimeError.Message != "bad key" {
				t.Fatalf("401 error = %v", err)
			}
		}
	}

	h.respond("/rest/search", http.StatusOK, `not json`)
	_, err = h.executor.Execute(ctx, ExecuteRequest{ActionID: "europe_pmc.search_publications", Input: map[string]any{"query": "x"}})
	assertRuntimeCode(t, err, "provider_error")

	h.respond("/rest/PMC1/fullTextXML", http.StatusOK, `not xml`)
	_, err = h.executor.Execute(ctx, ExecuteRequest{ActionID: "europe_pmc.get_full_text_xml", Input: map[string]any{"pmcid": "PMC1"}})
	assertRuntimeCode(t, err, "provider_error")

	h.respond("/annotations/annotationsByArticleIds", http.StatusOK, `[{"extId": "1"}]`)
	_, err = h.executor.Execute(ctx, ExecuteRequest{
		ActionID: "europe_pmc.get_annotations_by_articles",
		Input:    map[string]any{"articles": []any{map[string]any{"source": "MED", "id": "1"}}},
	})
	assertRuntimeCode(t, err, "provider_error")

	h.respond("/grist/get/query=x&resultType=lite&page=1&format=json", http.StatusOK, `{"RecordList": {}}`)
	_, err = h.executor.Execute(ctx, ExecuteRequest{ActionID: "europe_pmc.search_grants", Input: map[string]any{"query": "x"}})
	assertRuntimeCode(t, err, "provider_error")
}
