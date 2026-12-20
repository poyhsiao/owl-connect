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
