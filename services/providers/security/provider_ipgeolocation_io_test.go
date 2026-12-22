package security

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func ipgeolocationIOTestExecutor(t *testing.T, handler http.HandlerFunc) *ipgeolocationIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIpgeolocationIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestIpgeolocationIOExecutorLookupNormalizes(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	executor := ipgeolocationIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.Query()
		_, _ = io.WriteString(w, `{"ip":"8.8.8.8","hostname":"dns.google","location":{"country_code2":"US","country_name":"United States","city":"Mountain View","latitude":37.4,"longitude":-122.1},"country_metadata":{"calling_code":"1"},"network":{"asn":15169}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ipgeolocation_io.lookup_ip",
		Input: map[string]any{
			"ip":              "8.8.8.8",
			"fields":          []any{"location", "network"},
			"includeHostname": true,
			"includeSecurity": true,
		},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/v3/ipgeo" {
		t.Fatalf("path = %q", lastPath)
	}
	for name, value := range map[string]string{
		"apiKey":  "secret",
		"ip":      "8.8.8.8",
		"fields":  "location,network",
		"include": "hostname,security",
	} {
		if got := lastQuery.Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
	geolocation := out.(map[string]any)["geolocation"].(map[string]any)
	if geolocation["countryName"] != "United States" || geolocation["city"] != "Mountain View" {
		t.Fatalf("geolocation = %#v", geolocation)
	}
	if geolocation["callingCode"] != "1" {
		t.Fatalf("callingCode = %#v", geolocation["callingCode"])
	}
}

func TestIpgeolocationIOExecutorTimezoneAndAstronomy(t *testing.T) {
	t.Parallel()
	paths := make(map[string]url.Values)
	executor := ipgeolocationIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = r.URL.Query()
		if r.URL.Path == "/v3/timezone" {
			_, _ = io.WriteString(w, `{"timezone":"Asia/Taipei","date":"2026-12-22","week":51}`)
		} else {
			_, _ = io.WriteString(w, `{"date":"2026-12-22","sunrise":"06:30","moon_phase":"waxing"}`)
		}
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ipgeolocation_io.get_timezone",
		Input:       map[string]any{"lat": 25.03, "long": 121.56, "location": "Taipei", "timeZone": "Asia/Taipei"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("timezone: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ipgeolocation_io.get_astronomy",
		Input:       map[string]any{"ip": "8.8.8.8", "date": "2026-12-22"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("astronomy: %v", err)
	}
	if got := paths["/v3/timezone"].Get("tz"); got != "Asia/Taipei" {
		t.Fatalf("tz = %q", got)
	}
	if got := paths["/v3/timezone"].Get("lat"); got != "25.03" {
		t.Fatalf("lat = %q", got)
	}
	if got := paths["/v3/astronomy"].Get("date"); got != "2026-12-22" {
		t.Fatalf("date = %q", got)
	}
}

func TestIpgeolocationIOExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := ipgeolocationIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{"lat": "north"},
		{"lat": 91},
		{"long": -181},
		{"date": "2026/12/22"},
	} {
		action := "ipgeolocation_io.get_timezone"
		if _, present := input["date"]; present {
			action = "ipgeolocation_io.get_astronomy"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ipgeolocation_io.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestIpgeolocationIOExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"quota"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := ipgeolocationIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "ipgeolocation_io.lookup_ip",
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestIpgeolocationIOExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := ipgeolocationIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ipgeolocation_io.lookup_ip",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
