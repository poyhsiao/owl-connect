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

	for _, malformed := range []string{"this is not xml <", `<rss version="2.0"></rss>`, `<rss><channel><item>oops</item></channel></rss>`} {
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
