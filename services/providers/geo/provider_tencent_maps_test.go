package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tencentMapsTestCredentials = `{"apiKey":"maps-secret"}`

func newTencentMapsTestExecutor(t *testing.T, handler http.HandlerFunc) *tencentMapsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTencentMapsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTencentMapsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{
			action: "tencent_maps.geocode", input: map[string]any{"address": "Taipei"},
			wantPath: "/ws/geocoder/v1", wantQuery: map[string]string{"address": "Taipei", "key": "maps-secret"},
			response: `{"status":0,"result":{"title":"Taipei","location":{"lat":25.03,"lng":121.56}}}`, wantKey: "geocodes",
		},
		{
			action: "tencent_maps.reverse_geocode", input: map[string]any{"location": "25.03,121.56"},
			wantPath: "/ws/geocoder/v1", response: `{"status":0,"result":{"address":"Taipei"}}`, wantKey: "formattedAddress",
		},
		{
			action: "tencent_maps.search_places", input: map[string]any{"keywords": "cafe", "region": "Taipei", "autoExtend": float64(1)},
			wantPath: "/ws/place/v1/search", wantQuery: map[string]string{"keyword": "cafe", "boundary": "region(Taipei,1)"},
			response: `{"status":0,"count":1,"data":[{"id":"p1","title":"Cafe"}]}`, wantKey: "pois",
		},
		{
			action: "tencent_maps.search_places_around", input: map[string]any{"keywords": "cafe", "location": "25.03,121.56"},
			wantPath: "/ws/place/v1/search", wantQuery: map[string]string{"boundary": "nearby(25.03,121.56,1000)"},
			response: `{"status":0,"data":[]}`, wantKey: "pois",
		},
		{
			action: "tencent_maps.search_places_polygon", input: map[string]any{"polygon": "1,2;3,4", "keywords": "cafe"},
			wantPath: "/ws/place/v1/search_by_polygon", response: `{"status":0,"data":[]}`, wantKey: "pois",
		},
		{
			action: "tencent_maps.get_place_detail", input: map[string]any{"id": "p1"},
			wantPath: "/ws/place/v1/detail", response: `{"status":0,"result":{"id":"p1","title":"Cafe"}}`, wantKey: "pois",
		},
		{
			action: "tencent_maps.input_tips", input: map[string]any{"keywords": "cafe"},
			wantPath: "/ws/place/v1/suggestion", response: `{"status":0,"count":1,"data":[]}`, wantKey: "tips",
		},
		{
			action: "tencent_maps.ip_locate", wantPath: "/ws/location/v1/ip",
			response: `{"status":0,"result":{"ip":"1.2.3.4","location":{"lat":25,"lng":121}}}`, wantKey: "ip",
		},
		{
			action: "tencent_maps.district_search", input: map[string]any{"mode": "children"},
			wantPath: "/ws/district/v1/getchildren", response: `{"status":0,"data_version":2025,"result":[]}`, wantKey: "dataVersion",
		},
		{
			action: "tencent_maps.weather", input: map[string]any{"adcode": "110000"},
			wantPath: "/ws/weather/v1", response: `{"status":0,"result":{"realtime":[],"forecast":[]}}`, wantKey: "realtime",
		},
		{
			action: "tencent_maps.route_driving", input: map[string]any{"from": "A", "to": "B"},
			wantPath: "/ws/direction/v1/driving", response: `{"status":0,"result":{"routes":[]}}`, wantKey: "status",
		},
		{
			action: "tencent_maps.route_walking", input: map[string]any{"from": "A", "to": "B"},
			wantPath: "/ws/direction/v1/walking", response: `{"status":0,"result":{"routes":[]}}`, wantKey: "status",
		},
		{
			action: "tencent_maps.route_bicycling", input: map[string]any{"from": "A", "to": "B"},
			wantPath: "/ws/direction/v1/bicycling", response: `{"status":0,"result":{"routes":[]}}`, wantKey: "status",
		},
		{
			action: "tencent_maps.route_transit", input: map[string]any{"from": "A", "to": "B"},
			wantPath: "/ws/direction/v1/transit", response: `{"status":0,"result":{"routes":[]}}`, wantKey: "status",
		},
		{
			action: "tencent_maps.distance_matrix", input: map[string]any{"mode": "driving", "from": "A", "to": "B"},
			wantMethod: http.MethodPost, wantPath: "/ws/distance/v1/matrix",
			wantQuery: map[string]string{"mode": "driving"}, wantBody: map[string]any{"from": "A", "to": "B"},
			response: `{"status":0,"result":{"rows":[{"elements":[{"distance":100,"duration":20}]}]}}`, wantKey: "rows",
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTencentMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tencentMapsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTencentMapsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTencentMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if strings.Contains(r.URL.RawQuery, "rate") {
			_, _ = w.Write([]byte(`{"status":120,"message":"maps-secret rate limited"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":110,"message":"maps-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_maps.geocode", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_maps.geocode", Credentials: tencentMapsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_maps.district_search", Credentials: tencentMapsTestCredentials, Input: map[string]any{"mode": "invalid"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_maps.geocode", Credentials: tencentMapsTestCredentials, Input: map[string]any{"address": "Taipei"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "maps-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateExecutor := newTencentMapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"status":121,"message":"too many requests"}`))
	})
	_, err = rateExecutor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_maps.geocode", Credentials: tencentMapsTestCredentials, Input: map[string]any{"address": "rate"}})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tencent_maps.unknown", Credentials: tencentMapsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
