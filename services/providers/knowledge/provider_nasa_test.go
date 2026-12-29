package knowledge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nasaTestCredentials = `{"apiKey":"nasa-secret"}`

func newNasaTestExecutor(t *testing.T, handler http.HandlerFunc) *nasaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNasaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestNasaActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery string
	executor := newNasaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		switch {
		case strings.Contains(gotPath, "/DONKI/"), strings.Contains(gotPath, "/EPIC/"):
			_, _ = io.WriteString(w, `[{"date":"2026-01-01"}]`)
		case gotPath == "/planetary/apod":
			_, _ = io.WriteString(w, `{"date":"2026-01-01","title":"Pic","explanation":"Text","url":"https://x","media_type":"image","service_version":"v1"}`)
		case gotPath == "/neo/rest/v1/neo/browse":
			_, _ = io.WriteString(w, `{"links":{},"page":{"size":1,"total_elements":1,"total_pages":1,"number":0},"near_earth_objects":[]}`)
		case gotPath == "/neo/rest/v1/feed":
			_, _ = io.WriteString(w, `{"links":{},"element_count":0,"near_earth_objects":{}}`)
		default:
			_, _ = io.WriteString(w, `{"id":"2021277","name":"Asteroid"}`)
		}
	})

	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"nasa.get_apod", "/planetary/apod", map[string]any{"hd": true}},
		{"nasa.browse_neo", "/neo/rest/v1/neo/browse", map[string]any{"page": float64(0), "size": float64(1)}},
		{"nasa.get_neo_lookup", "/neo/rest/v1/neo/2021277", map[string]any{"asteroidId": "2021277"}},
		{"nasa.search_near_earth_objects", "/neo/rest/v1/feed", map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-03"}},
		{"nasa.get_donki_cme", "/DONKI/CME", map[string]any{"startDate": "2026-01-01"}},
		{"nasa.get_donki_cme_analysis", "/DONKI/CMEAnalysis", map[string]any{}},
		{"nasa.get_donki_gst", "/DONKI/GST", map[string]any{}},
		{"nasa.get_donki_ips", "/DONKI/IPS", map[string]any{}},
		{"nasa.get_donki_solar_flares", "/DONKI/FLR", map[string]any{}},
		{"nasa.get_donki_sep", "/DONKI/SEP", map[string]any{}},
		{"nasa.get_donki_mpc", "/DONKI/MPC", map[string]any{}},
		{"nasa.get_donki_rbe", "/DONKI/RBE", map[string]any{}},
		{"nasa.get_donki_hss", "/DONKI/HSS", map[string]any{}},
		{"nasa.get_donki_wsa_enlil", "/DONKI/WSAEnlilSimulations", map[string]any{}},
		{"nasa.get_donki_notifications", "/DONKI/notifications", map[string]any{}},
		{"nasa.get_epic_natural", "/EPIC/api/natural", map[string]any{}},
		{"nasa.get_epic_natural_date", "/EPIC/api/natural/date/2026-01-01", map[string]any{"date": "2026-01-01"}},
		{"nasa.list_epic_natural_dates", "/EPIC/api/natural/all", map[string]any{}},
		{"nasa.get_epic_enhanced", "/EPIC/api/enhanced", map[string]any{}},
		{"nasa.get_epic_enhanced_date", "/EPIC/api/enhanced/date/2026-01-01", map[string]any{"date": "2026-01-01"}},
		{"nasa.list_epic_enhanced_dates", "/EPIC/api/enhanced/all", map[string]any{}},
		{"nasa.get_epic_aerosol", "/EPIC/api/aerosol", map[string]any{}},
		{"nasa.get_epic_aerosol_date", "/EPIC/api/aerosol/date/2026-01-01", map[string]any{"date": "2026-01-01"}},
		{"nasa.list_epic_aerosol_dates", "/EPIC/api/aerosol/all", map[string]any{}},
		{"nasa.get_epic_cloud", "/EPIC/api/cloud", map[string]any{}},
		{"nasa.get_epic_cloud_date", "/EPIC/api/cloud/date/2026-01-01", map[string]any{"date": "2026-01-01"}},
		{"nasa.list_epic_cloud_dates", "/EPIC/api/cloud/all", map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nasaTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodGet || gotPath != tc.path || !strings.Contains(gotQuery, "api_key=nasa-secret") || out == nil {
				t.Errorf("got %s %s?%s out=%#v", gotMethod, gotPath, gotQuery, out)
			}
		})
	}
}

func TestNasaEpicDatesFallbackAndErrors(t *testing.T) {
	t.Parallel()

	fallbackExecutor := newNasaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/EPIC/api/natural/available" {
			_, _ = io.WriteString(w, `[{"date":"2026-02-02"}]`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"msg":"not found"}`)
	})
	out, err := fallbackExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasa.list_epic_natural_dates", Credentials: nasaTestCredentials,
	})
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	dates, _ := out.(map[string]any)["dates"].([]any)
	if len(dates) != 1 || dates[0] != "2026-02-02" {
		t.Fatalf("unexpected dates: %#v", out)
	}

	executor := newNasaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"msg":"invalid nasa-secret"}`)
	})

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasa.get_neo_lookup", Credentials: nasaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nasa.search_near_earth_objects",
		Input:       map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-20"},
		Credentials: nasaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasa.get_apod", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasa.unknown", Credentials: nasaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nasa.get_apod", Credentials: nasaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nasa-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
