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

func TestIQAirAirvisualExecutorActions(t *testing.T) {
	t.Parallel()
	var paths []string
	executor := NewIQAirAirvisualExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/city", "/nearest_city":
			_, _ = io.WriteString(w, `{"status":"success","data":{"city":"San Francisco","state":"CA","country":"US"}}`)
		case "/states":
			_, _ = io.WriteString(w, `{"status":"success","data":[{"state":"CA"}]}`)
		case "/cities":
			_, _ = io.WriteString(w, `{"status":"success","data":[{"city":"San Francisco"}]}`)
		default:
			_, _ = io.WriteString(w, `{"status":"success","data":[{"country":"US"}]}`)
		}
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"iqair_airvisual.list_supported_countries", map[string]any{}},
		{"iqair_airvisual.list_supported_states", map[string]any{"country": "US"}},
		{"iqair_airvisual.list_supported_cities", map[string]any{"country": "US", "state": "CA"}},
		{"iqair_airvisual.get_nearest_city", map[string]any{"latitude": float64(37.7), "longitude": float64(-122.4)}},
		{"iqair_airvisual.get_city_data", map[string]any{"country": "US", "state": "CA", "city": "San Francisco"}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if len(paths) != 5 || !strings.Contains(paths[3], "lat=37.7") {
		t.Fatalf("paths = %#v", paths)
	}
	for _, path := range paths {
		if !strings.Contains(path, "key=secret") {
			t.Fatalf("missing key in %q", path)
		}
	}
}

func TestIQAirAirvisualExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIQAirAirvisualExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "iqair_airvisual.list_supported_countries", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"iqair_airvisual.get_city_data", map[string]any{"country": "US"}},
		{"iqair_airvisual.get_nearest_city", map[string]any{"latitude": float64(1)}},
		{"iqair_airvisual.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestIQAirAirvisualExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIQAirAirvisualExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"status":"fail","data":{"message":"call_limit_reached secret"}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "iqair_airvisual.list_supported_countries", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
