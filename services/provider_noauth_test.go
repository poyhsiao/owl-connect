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
