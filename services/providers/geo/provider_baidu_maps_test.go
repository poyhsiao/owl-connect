package geo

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

func baiduMapsTestExecutor(t *testing.T, handler http.HandlerFunc) *baiduMapsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBaiduMapsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func baiduMapsExecute(executor *baiduMapsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBaiduMapsExecutorGeocode(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := baiduMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/geocoding/v3/" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":0,"result":{"location":{"lng":116.404,"lat":39.915},"precise":1,"confidence":50,"comprehension":100,"level":"门牌号"}}`)
	})

	out, err := baiduMapsExecute(executor, "baidu_maps.geocode", map[string]any{"address": "天安门", "city": "北京市"}, `{"apiKey":"secret","sk":"signing-key"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("ak") != "secret" || lastQuery.Get("address") != "天安门" || lastQuery.Get("city") != "北京市" || lastQuery.Get("output") != "json" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("timestamp") == "" || len(lastQuery.Get("sn")) != 32 {
		t.Fatalf("signed query = %v", lastQuery)
	}
	result := out.(map[string]any)
	if result["location"] != "39.915,116.404" || result["precise"] != 1 || result["confidence"] != 50 {
		t.Fatalf("result = %#v", result)
	}
	raw := result["result"].(map[string]any)
	if raw["level"] != "门牌号" {
		t.Fatalf("raw result = %#v", raw)
	}
}

func TestBaiduMapsExecutorPlaceSearch(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := baiduMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/place/v2/search" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":0,"message":"ok","total":2,"results":[{"name":"Cafe","location":{"lng":116.4,"lat":39.9}}]}`)
	})

	out, err := baiduMapsExecute(executor, "baidu_maps.search_places", map[string]any{
		"query": "cafe", "region": "北京", "city_limit": 1, "scope": 2, "page_size": 20, "page_num": 0,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("ak") != "secret" || lastQuery.Get("query") != "cafe" || lastQuery.Get("region") != "北京" ||
		lastQuery.Get("city_limit") != "1" || lastQuery.Get("scope") != "2" || lastQuery.Get("page_size") != "20" || lastQuery.Get("page_num") != "0" {
		t.Fatalf("query = %v", lastQuery)
	}
	result := out.(map[string]any)
	if result["total"] != 2 {
		t.Fatalf("result = %#v", result)
	}
	if results := result["results"].([]any); len(results) != 1 {
		t.Fatalf("results = %#v", results)
	}
}

func TestBaiduMapsExecutorRoute(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := baiduMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/directionlite/v1/driving" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":0,"message":"ok","result":{"origin":{"lng":1,"lat":2},"destination":{"lng":3,"lat":4},"routes":[{"distance":10}]}}`)
	})

	out, err := baiduMapsExecute(executor, "baidu_maps.route_driving", map[string]any{
		"origin": "2,1", "destination": "4,3", "tactics": 2, "tactics_in_city": 3, "alternatives": 3,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("origin") != "2,1" || lastQuery.Get("destination") != "4,3" || lastQuery.Get("tactics") != "2" ||
		lastQuery.Get("tactics_in_city") != "3" || lastQuery.Get("alternatives") != "3" {
		t.Fatalf("query = %v", lastQuery)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	if routes := result["routes"].([]any); len(routes) != 1 {
		t.Fatalf("routes = %#v", routes)
	}
	if _, ok := result["origin"].(map[string]any); !ok {
		t.Fatalf("origin = %#v", result["origin"])
	}
}

func TestBaiduMapsExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := baiduMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	tests := []struct {
		action string
		input  map[string]any
	}{
		{"baidu_maps.geocode", map[string]any{}},
		{"baidu_maps.reverse_geocode", map[string]any{}},
		{"baidu_maps.search_places", map[string]any{}},
		{"baidu_maps.search_places_around", map[string]any{"query": "cafe"}},
		{"baidu_maps.search_places_polygon", map[string]any{"query": "cafe"}},
		{"baidu_maps.get_place_detail", map[string]any{}},
		{"baidu_maps.input_tips", map[string]any{}},
		{"baidu_maps.district_search", map[string]any{}},
		{"baidu_maps.weather", map[string]any{}},
		{"baidu_maps.route_driving", map[string]any{"destination": "4,3"}},
		{"baidu_maps.route_walking", map[string]any{"origin": "2,1"}},
	}
	for _, test := range tests {
		_, err := baiduMapsExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := baiduMapsExecute(executor, "baidu_maps.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBaiduMapsExecutorStatusErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limit status", http.StatusOK, `{"status":302,"message":"quota"}`, "rate_limited"},
		{"concurrency status", http.StatusOK, `{"status":401,"message":"busy"}`, "rate_limited"},
		{"http rate limit", http.StatusTooManyRequests, `{"status":0}`, "rate_limited"},
		{"input status", http.StatusOK, `{"status":5,"message":"bad param"}`, "invalid_input"},
		{"auth status", http.StatusOK, `{"status":101,"message":"invalid ak"}`, "provider_error"},
		{"unknown status", http.StatusOK, `{"status":999,"message":"unknown"}`, "provider_error"},
		{"missing status", http.StatusOK, `{}`, "provider_error"},
		{"http error", http.StatusInternalServerError, `{"status":0}`, "provider_error"},
		{"http unauthorized", http.StatusUnauthorized, `{"status":0}`, "provider_error"},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := baiduMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := baiduMapsExecute(executor, "baidu_maps.geocode", map[string]any{"address": "x"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestBaiduMapsExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"not json", `[1,2]`, ""} {
		executor := baiduMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})

		_, err := baiduMapsExecute(executor, "baidu_maps.geocode", map[string]any{"address": "x"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestBaiduMapsProxySignsNormalizedPathAndRedactsSK(t *testing.T) {
	t.Parallel()

	var gotPath, gotRawQuery string
	var gotQuery url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotRawQuery, gotQuery = r.URL.Path, r.URL.RawQuery, r.URL.Query()
		_, _ = io.WriteString(w, `{"sk":"sk-secret","ak":"ak-1"}`)
	})
	proxy := NewBaiduMapsProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method:      http.MethodGet,
		Path:        "/geocoding/v3/?foo=bar",
		Query:       url.Values{"address": {"Taipei"}},
		Credentials: `{"apiKey":"ak-1","sk":"sk-secret"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if gotPath != "/geocoding/v3/" || gotQuery.Get("foo") != "bar" || gotQuery.Get("address") != "Taipei" || gotQuery.Get("ak") != "ak-1" {
		t.Fatalf("upstream request = %s?%s", gotPath, gotRawQuery)
	}
	signed := baiduMapsCloneQuery(gotQuery)
	sn := signed.Get("sn")
	signed.Del("sn")
	if want := baiduMapsSN(gotPath, signed.Encode(), "sk-secret"); sn != want {
		t.Fatalf("sn = %q, want %q", sn, want)
	}
	if strings.Contains(string(response.Body), "sk-secret") {
		t.Fatalf("SK leaked in proxy body: %s", response.Body)
	}
}

func TestBaiduMapsExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := baiduMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := baiduMapsExecute(executor, "baidu_maps.geocode", map[string]any{"address": "x"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
