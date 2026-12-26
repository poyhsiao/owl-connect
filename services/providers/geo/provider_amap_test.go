package geo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func amapTestExecutor(t *testing.T, handler http.HandlerFunc) *amapExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAmapExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func amapExecute(executor *amapExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAmapExecutorGeocode(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/geocode/geo" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":"1","geocodes":[{"formatted_address":"北京市朝阳区","country":"中国","province":"北京市","city":["北京市"],"district":"朝阳区","adcode":"110105","location":"116.48,39.99"}]}`)
	})

	out, err := amapExecute(executor, "amap.geocode", map[string]any{"address": "朝阳区", "city": "北京"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("key") != "secret" || lastQuery.Get("address") != "朝阳区" || lastQuery.Get("city") != "北京" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	geocodes, ok := result["geocodes"].([]any)
	if !ok || len(geocodes) != 1 {
		t.Fatalf("geocodes = %#v", result["geocodes"])
	}
	geocode := geocodes[0].(map[string]any)
	if geocode["formattedAddress"] != "北京市朝阳区" || !reflect.DeepEqual(geocode["city"], []string{"北京市"}) {
		t.Fatalf("geocode = %#v", geocode)
	}
	if _, exists := geocode["country"]; !exists {
		t.Fatalf("country missing from %#v", geocode)
	}
}

func TestAmapExecutorReverseGeocode(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/geocode/regeo" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":"1","regeocode":{"formatted_address":"天安门","addressComponent":{"city":"北京"},"pois":[{"id":"p1"}],"roads":[],"roadinters":[],"aois":[]}}`)
	})

	out, err := amapExecute(executor, "amap.reverse_geocode", map[string]any{"location": "116.39,39.9", "radius": 500, "extensions": "all", "roadLevel": 1}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("radius") != "500" || lastQuery.Get("extensions") != "all" || lastQuery.Get("roadlevel") != "1" {
		t.Fatalf("query = %v", lastQuery)
	}
	result := out.(map[string]any)
	if result["formattedAddress"] != "天安门" {
		t.Fatalf("output = %#v", result)
	}
	if _, exists := result["addressComponent"]; !exists {
		t.Fatalf("addressComponent missing from %#v", result)
	}
}

func TestAmapExecutorPlaceSearch(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v5/place/text" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":"1","count":"2","pois":[{"id":"p1","name":"Cafe","cityname":"北京","extra":"ignored"}]}`)
	})

	out, err := amapExecute(executor, "amap.search_places", map[string]any{
		"keywords": "cafe", "region": "北京", "cityLimit": true, "types": "010000", "pageNum": 2, "pageSize": 10, "showFields": "business",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("city_limit") != "true" || lastQuery.Get("page_num") != "2" || lastQuery.Get("page_size") != "10" || lastQuery.Get("show_fields") != "business" {
		t.Fatalf("query = %v", lastQuery)
	}
	result := out.(map[string]any)
	if result["count"] != "2" {
		t.Fatalf("count = %#v", result["count"])
	}
	pois := result["pois"].([]any)
	poi := pois[0].(map[string]any)
	if poi["name"] != "Cafe" || poi["cityname"] != "北京" {
		t.Fatalf("poi = %#v", poi)
	}
	if _, exists := poi["extra"]; exists {
		t.Fatalf("poi kept an unnormalized field: %#v", poi)
	}
}

func TestAmapExecutorWeather(t *testing.T) {
	t.Parallel()
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/weather/weatherInfo" {
			t.Errorf("path = %s", r.URL.Path)
		}
		switch r.URL.Query().Get("extensions") {
		case "all":
			_, _ = io.WriteString(w, `{"status":"1","forecasts":[{"city":"北京"}]}`)
		default:
			_, _ = io.WriteString(w, `{"status":"1","lives":[{"city":"北京"}]}`)
		}
	})

	base, err := amapExecute(executor, "amap.weather", map[string]any{"city": "110000"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute base: %v", err)
	}
	if lives, ok := base.(map[string]any)["lives"].([]map[string]any); !ok || len(lives) != 1 {
		t.Fatalf("base output = %#v", base)
	}

	all, err := amapExecute(executor, "amap.weather", map[string]any{"city": "110000", "extensions": "all"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute all: %v", err)
	}
	if forecasts, ok := all.(map[string]any)["forecasts"].([]map[string]any); !ok || len(forecasts) != 1 {
		t.Fatalf("all output = %#v", all)
	}
}

func TestAmapExecutorSimpleRoute(t *testing.T) {
	t.Parallel()
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v5/direction/walking" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"status":"1","route":{"origin":"1,1","destination":"2,2","paths":[{"distance":"100","steps":[{"instruction":"go"}],"cost":{"duration":"10"}}]}}`)
	})

	out, err := amapExecute(executor, "amap.route_walking", map[string]any{"origin": "1,1", "destination": "2,2", "showFields": "cost"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	route := out.(map[string]any)["route"].(map[string]any)
	if route["origin"] != "1,1" || route["destination"] != "2,2" {
		t.Fatalf("route = %#v", route)
	}
	path := route["paths"].([]any)[0].(map[string]any)
	if path["distance"] != "100" {
		t.Fatalf("path = %#v", path)
	}
	if cost, ok := path["cost"].(map[string]any); !ok || cost["duration"] != "10" {
		t.Fatalf("cost = %#v", path["cost"])
	}
}

func TestAmapExecutorTransitRouteCost(t *testing.T) {
	t.Parallel()
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v5/direction/transit/integrated" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"status":"1","route":{"origin":"o","destination":"d","cost":{"taxi_fee":"5"},"transits":[{"distance":"1","nightflag":"0","cost":{"duration":"2"},"segments":[{"walking":{"distance":"1"},"cost":{"transit_fee":"3"}}]}]}}`)
	})

	withoutCost, err := amapExecute(executor, "amap.route_transit", map[string]any{"origin": "o", "destination": "d", "originCity": "c1", "destinationCity": "c2"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute without cost: %v", err)
	}
	route := withoutCost.(map[string]any)["route"].(map[string]any)
	if _, exists := route["cost"]; exists {
		t.Fatalf("route kept cost without show_fields: %#v", route)
	}
	transit := route["transits"].([]any)[0].(map[string]any)
	if _, exists := transit["cost"]; exists {
		t.Fatalf("transit kept cost without show_fields: %#v", transit)
	}
	segment := transit["segments"].([]any)[0].(map[string]any)
	if _, exists := segment["cost"]; exists {
		t.Fatalf("segment kept cost without show_fields: %#v", segment)
	}

	withCost, err := amapExecute(executor, "amap.route_transit", map[string]any{"origin": "o", "destination": "d", "originCity": "c1", "destinationCity": "c2", "showFields": "cost"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute with cost: %v", err)
	}
	route = withCost.(map[string]any)["route"].(map[string]any)
	if cost := route["cost"].(map[string]any); cost["taxi_fee"] != "5" {
		t.Fatalf("route cost = %#v", cost)
	}
	transit = route["transits"].([]any)[0].(map[string]any)
	if cost := transit["cost"].(map[string]any); cost["duration"] != "2" {
		t.Fatalf("transit cost = %#v", cost)
	}
	segment = transit["segments"].([]any)[0].(map[string]any)
	if cost := segment["cost"].(map[string]any); cost["transit_fee"] != "3" {
		t.Fatalf("segment cost = %#v", cost)
	}
}

func TestAmapExecutorIPLocateRequiresIP(t *testing.T) {
	t.Parallel()
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	_, err := amapExecute(executor, "amap.ip_locate", map[string]any{}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAmapExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	tests := []struct {
		action string
		input  map[string]any
	}{
		{"amap.geocode", map[string]any{}},
		{"amap.geocode", map[string]any{"address": ""}},
		{"amap.geocode", map[string]any{"address": 42}},
		{"amap.reverse_geocode", map[string]any{}},
		{"amap.reverse_geocode", map[string]any{"location": "1,1", "radius": "500"}},
		{"amap.search_places", map[string]any{}},
		{"amap.search_places_around", map[string]any{}},
		{"amap.search_places_polygon", map[string]any{}},
		{"amap.get_place_detail", map[string]any{}},
		{"amap.input_tips", map[string]any{}},
		{"amap.district_search", map[string]any{}},
		{"amap.weather", map[string]any{}},
		{"amap.route_driving", map[string]any{"destination": "2,2"}},
		{"amap.route_walking", map[string]any{"origin": "1,1"}},
		{"amap.route_transit", map[string]any{"origin": "o", "destination": "d", "originCity": "c1"}},
	}
	for _, test := range tests {
		_, err := amapExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := amapExecute(executor, "amap.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAmapExecutorStatusErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"auth info", http.StatusOK, `{"status":"0","info":"INVALID_USER_KEY","infocode":"10001"}`, "provider_error"},
		{"auth infocode", http.StatusOK, `{"status":"0","info":"OTHER","infocode":"10002"}`, "provider_error"},
		{"auth status", http.StatusUnauthorized, `{"status":"0"}`, "provider_error"},
		{"rate info", http.StatusOK, `{"status":"0","info":"ACCESS_TOO_FREQUENT"}`, "rate_limited"},
		{"rate infocode", http.StatusOK, `{"status":"0","infocode":"10003"}`, "rate_limited"},
		{"rate status", http.StatusTooManyRequests, `{"status":"0"}`, "rate_limited"},
		{"input info", http.StatusOK, `{"status":"0","info":"INVALID_PARAMS"}`, "invalid_input"},
		{"input infocode", http.StatusOK, `{"status":"0","infocode":"18001"}`, "invalid_input"},
		{"input status", http.StatusBadRequest, `{"status":"0"}`, "invalid_input"},
		{"unknown info", http.StatusOK, `{"status":"0","info":"SOMETHING_ELSE"}`, "provider_error"},
		{"http error with success status", http.StatusInternalServerError, `{"status":"1"}`, "provider_error"},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := amapExecute(executor, "amap.geocode", map[string]any{"address": "x"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAmapExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"not json", `[1,2]`} {
		executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})

		_, err := amapExecute(executor, "amap.geocode", map[string]any{"address": "x"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestAmapExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := amapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := amapExecute(executor, "amap.geocode", map[string]any{"address": "x"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
