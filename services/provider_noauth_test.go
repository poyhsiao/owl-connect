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
