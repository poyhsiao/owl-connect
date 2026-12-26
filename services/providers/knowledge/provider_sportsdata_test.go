package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sportsdataTestCredentials = `{"apiKey":"sportsdata-secret"}`

func newSportsdataTestExecutor(t *testing.T, handler http.HandlerFunc) *sportsdataExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSportsdataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSportsdataActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path, field string
		input               map[string]any
	}{
		{"sportsdata.list_sports", "/sports", "sports", nil},
		{"sportsdata.list_competitions", "/soccer/competitions", "competitions", map[string]any{"sport": "soccer"}},
		{"sportsdata.list_seasons", "/soccer/epl/seasons", "seasons", map[string]any{"sport": "soccer", "competition": "epl"}},
		{"sportsdata.list_phases", "/soccer/epl/phases/2024", "phases", map[string]any{"sport": "soccer", "competition": "epl", "seasonId": "2024"}},
		{"sportsdata.list_teams", "/soccer/epl/teams/2024", "teams", map[string]any{"sport": "soccer", "competition": "epl", "seasonId": "2024"}},
		{"sportsdata.list_athletes", "/soccer/epl/athletes", "athletes", map[string]any{"sport": "soccer", "competition": "epl"}},
		{"sportsdata.list_venues", "/soccer/epl/venues", "venues", map[string]any{"sport": "soccer", "competition": "epl"}},
		{"sportsdata.list_event_schedule_by_date", "/soccer/epl/event-schedules/by-date/2024-01-01", "events", map[string]any{"sport": "soccer", "competition": "epl", "date": "2024-01-01"}},
		{"sportsdata.list_event_schedule_by_phase", "/soccer/epl/event-schedules/by-phase/p1", "events", map[string]any{"sport": "soccer", "competition": "epl", "phaseId": "p1"}},
		{"sportsdata.list_event_results_by_date", "/soccer/epl/event-results/by-date/2024-01-01", "events", map[string]any{"sport": "soccer", "competition": "epl", "date": "2024-01-01"}},
		{"sportsdata.list_live_event_results_by_date", "/soccer/epl/event-results-live/by-date/2024-01-01", "events", map[string]any{"sport": "soccer", "competition": "epl", "date": "2024-01-01"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSportsdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if r.Header.Get(sportsdataAPIKeyHeader) != "sportsdata-secret" {
					t.Errorf("api key header = %q", r.Header.Get(sportsdataAPIKeyHeader))
				}
				_, _ = w.Write([]byte(`[{"id":1}]`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sportsdataTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %v, want object", out)
			}
			items, ok := result[tc.field].([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("output = %v, want one %s item", out, tc.field)
			}
		})
	}
}

func TestSportsdataValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSportsdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sportsdata-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sportsdata.list_sports", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sportsdata.list_competitions", Credentials: sportsdataTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sportsdata.list_sports", Credentials: sportsdataTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sportsdata-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sportsdata.unknown", Credentials: sportsdataTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
