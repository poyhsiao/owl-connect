package geo

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bigDataCloudTestCredentials = `{"apiKey":"secret"}`

func newBigDataCloudTestExecutor(t *testing.T, handler http.HandlerFunc) *bigDataCloudExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBigDataCloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBigDataCloudActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		query   map[string]string
		payload string
	}{
		{
			name:    "country by ip",
			action:  "big_data_cloud.get_country_by_ip",
			input:   map[string]any{"ip": "8.8.8.8", "localityLanguage": "en"},
			path:    "/data/country-by-ip",
			query:   map[string]string{"ip": "8.8.8.8", "localityLanguage": "en", "key": "secret"},
			payload: `{"ip":"8.8.8.8","country":{"isoAlpha2":"US","name":"United States"}}`,
		},
		{
			name:    "network by ip",
			action:  "big_data_cloud.get_network_by_ip",
			input:   map[string]any{"ip": "1.1.1.1"},
			path:    "/data/network-by-ip",
			query:   map[string]string{"ip": "1.1.1.1", "key": "secret"},
			payload: `{"ip":"1.1.1.1","organisation":"Cloudflare","bgpPrefix":"1.1.1.0/24"}`,
		},
		{
			name:    "timezone by ip",
			action:  "big_data_cloud.get_timezone_by_ip",
			input:   map[string]any{"ip": "8.8.8.8", "utcReference": float64(1700000000)},
			path:    "/data/timezone-by-ip",
			query:   map[string]string{"ip": "8.8.8.8", "utcReference": "1700000000", "key": "secret"},
			payload: `{"ianaTimeId":"America/Los_Angeles","utcOffsetSeconds":-28800}`,
		},
		{
			name:    "reverse geocode",
			action:  "big_data_cloud.reverse_geocode_with_timezone",
			input:   map[string]any{"latitude": 25.03, "longitude": 121.56, "localityLanguage": "zh"},
			path:    "/data/reverse-geocode-with-timezone",
			query:   map[string]string{"latitude": "25.03", "longitude": "121.56", "localityLanguage": "zh", "key": "secret"},
			payload: `{"latitude":25.03,"longitude":121.56,"city":"Taipei","timeZone":{"ianaTimeId":"Asia/Taipei"}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var gotQuery url.Values
			executor := newBigDataCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				gotQuery = r.URL.Query()
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: bigDataCloudTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			for name, want := range test.query {
				if got := gotQuery.Get(name); got != want {
					t.Errorf("query %s = %q, want %q", name, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok || len(record) == 0 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestBigDataCloudInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBigDataCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing latitude", "big_data_cloud.reverse_geocode_with_timezone", map[string]any{"longitude": 121.5}},
		{"missing longitude", "big_data_cloud.reverse_geocode_with_timezone", map[string]any{"latitude": 25}},
		{"latitude out of range", "big_data_cloud.reverse_geocode_with_timezone", map[string]any{"latitude": 91, "longitude": 0}},
		{"longitude out of range", "big_data_cloud.reverse_geocode_with_timezone", map[string]any{"latitude": 0, "longitude": 181}},
		{"negative utc reference", "big_data_cloud.get_timezone_by_ip", map[string]any{"utcReference": float64(-1)}},
		{"fractional utc reference", "big_data_cloud.get_timezone_by_ip", map[string]any{"utcReference": 1.5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: bigDataCloudTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBigDataCloudUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"forbidden", http.StatusForbidden, `{"message":"blocked"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"bad ip"}`, "provider_error", 400},
		{"not found", http.StatusNotFound, `{"description":"no such endpoint"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBigDataCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "big_data_cloud.get_country_by_ip",
				Input:       map[string]any{"ip": "8.8.8.8"},
				Credentials: bigDataCloudTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBigDataCloudInvalidResponse(t *testing.T) {
	t.Parallel()

	executor := newBigDataCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[1,2,3]`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "big_data_cloud.get_country_by_ip",
		Credentials: bigDataCloudTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBigDataCloudCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBigDataCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "big_data_cloud.get_country_by_ip", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBigDataCloudUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBigDataCloudExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "big_data_cloud.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
