package geo

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func foursquareTestExecutor(t *testing.T, handler http.HandlerFunc) *foursquareExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFoursquareExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func foursquareExecute(executor *foursquareExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFoursquareSearchPlaces(t *testing.T) {
	t.Parallel()
	var path, authorization string
	var query map[string][]string
	executor := foursquareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, `{"results":[{"fsq_id":"p1","name":"Cafe"}],"context":{"geo_bounds":{}}}`)
	})

	out, err := foursquareExecute(executor, "foursquare.search_places", map[string]any{
		"near": "New York", "query": "coffee", "limit": float64(5), "fields": []any{"name", "description"},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/v3/places/search" || authorization != "fsq3 secret" {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if query["ll"] != nil || query["limit"][0] != "5" || query["fields"][0] != "name,description,fsq_id" {
		t.Fatalf("query = %#v", query)
	}
	if out.(map[string]any)["results"].([]any)[0].(map[string]any)["name"] != "Cafe" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFoursquareNearbyAndDetails(t *testing.T) {
	t.Parallel()
	var path string
	var query map[string][]string
	executor := foursquareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.Query()
		switch {
		case strings.HasSuffix(path, "/photos"):
			_, _ = io.WriteString(w, `[{"id":"ph1"}]`)
		case strings.HasSuffix(path, "/tips"):
			_, _ = io.WriteString(w, `{"results":[{"id":"tip1"}]}`)
		case strings.Contains(path, "/places/"):
			_, _ = io.WriteString(w, `{"fsq_id":"p1","name":"Cafe"}`)
		default:
			_, _ = io.WriteString(w, `{"results":[{"fsq_id":"p1","name":"Cafe"}]}`)
		}
	})

	_, err := foursquareExecute(executor, "foursquare.get_nearby_places", map[string]any{
		"latitude": 40.7, "longitude": -74.0,
	}, `{"apiKey":"secret"}`)
	if err != nil || path != "/v3/places/nearby" || query["ll"][0] != "40.7,-74" {
		t.Fatalf("nearby: path=%s query=%#v err=%v", path, query, err)
	}
	out, err := foursquareExecute(executor, "foursquare.get_place", map[string]any{"fsqId": "p/1"}, `{"apiKey":"secret"}`)
	if err != nil || path != "/v3/places/p/1" || out.(map[string]any)["name"] != "Cafe" {
		t.Fatalf("get_place: path=%s out=%#v err=%v", path, out, err)
	}
	out, err = foursquareExecute(executor, "foursquare.get_place_photos", map[string]any{"fsqId": "p1"}, `{"apiKey":"secret"}`)
	if err != nil || len(out.(map[string]any)["photos"].([]any)) != 1 {
		t.Fatalf("photos: out=%#v err=%v", out, err)
	}
	out, err = foursquareExecute(executor, "foursquare.get_place_tips", map[string]any{"fsqId": "p1"}, `{"apiKey":"secret"}`)
	if err != nil || len(out.(map[string]any)["tips"].([]any)) != 1 {
		t.Fatalf("tips: out=%#v err=%v", out, err)
	}
}

func TestFoursquareValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := foursquareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"foursquare.search_places", nil},
		{"foursquare.search_places", map[string]any{"latitude": 40.7}},
		{"foursquare.search_places", map[string]any{"near": "NY", "openNow": true, "openAt": "2026-01-01T10:00"}},
		{"foursquare.search_places", map[string]any{"near": "NY", "minPrice": 3, "maxPrice": 1}},
		{"foursquare.get_nearby_places", nil},
		{"foursquare.get_place", nil},
	} {
		_, err := foursquareExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := foursquareExecute(executor, "foursquare.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = foursquareExecute(executor, "foursquare.search_places", map[string]any{"near": "NY"}, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"invalid near"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := foursquareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := foursquareExecute(executor, "foursquare.search_places", map[string]any{"near": "NY"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
