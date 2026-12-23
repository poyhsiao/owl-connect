package geo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func aviationstackTestExecutor(t *testing.T, handler http.HandlerFunc) *aviationstackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAviationstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func aviationstackExecute(executor *aviationstackExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAviationstackExecutorSearchFlights(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := aviationstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/flights" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"pagination":{"limit":10,"offset":0,"count":1,"total":1},"data":[{"flight_date":"2024-01-01","flight_status":"active","departure":{"airport":"San Francisco","iata":"SFO","delay":5,"scheduled":"2024-01-01T00:00:00"},"arrival":{"airport":"Dallas","iata":"DFW"},"airline":{"name":"United","iata":"UA","icao":"UAL"},"flight":{"number":"123","iata":"UA123","icao":"UAL123"},"aircraft":{"registration":"N1"},"live":{"latitude":37.5,"is_ground":false}}]}`)
	})

	out, err := aviationstackExecute(executor, "aviationstack.search_flights", map[string]any{
		"limit": 10, "flightDate": "2024-01-01", "flightStatus": "active", "depIata": "SFO", "minDelayDep": 0,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("access_key") != "secret" || lastQuery.Get("limit") != "10" || lastQuery.Get("flight_date") != "2024-01-01" ||
		lastQuery.Get("flight_status") != "active" || lastQuery.Get("dep_iata") != "SFO" || lastQuery.Get("min_delay_dep") != "0" {
		t.Fatalf("query = %v", lastQuery)
	}
	result := out.(map[string]any)
	pagination := result["pagination"].(map[string]any)
	if pagination["total"] != 1 {
		t.Fatalf("pagination = %#v", pagination)
	}
	flights := result["flights"].([]any)
	flight := flights[0].(map[string]any)
	departure := flight["departure"].(map[string]any)
	if flight["flightStatus"] != "active" || departure["delay"] != 5 {
		t.Fatalf("flight = %#v", flight)
	}
	live := flight["live"].(map[string]any)
	if live["latitude"] != 37.5 || live["isGround"] != false {
		t.Fatalf("live = %#v", live)
	}
	if _, ok := flight["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", flight["raw"])
	}
}

func TestAviationstackExecutorListAirports(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := aviationstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/airports" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"pagination":{"limit":1,"offset":0,"count":1,"total":1},"data":[{"id":"1","airport_name":"SFO Intl","iata_code":"SFO","latitude":37.6,"country_name":"United States","city_iata_code":"SFO"}]}`)
	})

	out, err := aviationstackExecute(executor, "aviationstack.list_airports", map[string]any{"search": "SFO"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("search") != "SFO" {
		t.Fatalf("query = %v", lastQuery)
	}
	result := out.(map[string]any)
	airports := result["airports"].([]any)
	airport := airports[0].(map[string]any)
	if airport["name"] != "SFO Intl" || airport["iataCode"] != "SFO" || airport["latitude"] != 37.6 {
		t.Fatalf("airport = %#v", airport)
	}
}

func TestAviationstackExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := aviationstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	_, err := aviationstackExecute(executor, "aviationstack.search_flights", map[string]any{"limit": "many"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = aviationstackExecute(executor, "aviationstack.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAviationstackExecutorStatusErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limit", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "provider_error"},
		{"error object status", http.StatusOK, `{"error":{"status":400,"message":"bad request"}}`, "provider_error"},
		{"error object without status", http.StatusOK, `{"error":{"message":"boom"}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"error":{"message":"boom"}}`, "provider_error"},
		{"missing data", http.StatusOK, `{"pagination":{"limit":1,"offset":0,"count":0,"total":0}}`, "provider_error"},
		{"missing pagination", http.StatusOK, `{"data":[]}`, "provider_error"},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := aviationstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := aviationstackExecute(executor, "aviationstack.search_routes", nil, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAviationstackExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"not json", `[1,2]`, ""} {
		executor := aviationstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})

		_, err := aviationstackExecute(executor, "aviationstack.list_cities", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestAviationstackExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := aviationstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := aviationstackExecute(executor, "aviationstack.list_countries", nil, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
