package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const trendshiftTestCredentials = `{"apiKey":"trendshift-secret"}`

func newTrendshiftTestExecutor(t *testing.T, handler http.HandlerFunc) *trendshiftExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTrendshiftExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTrendshiftActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
	}{
		{"trendshift.list_engagement_spikes", map[string]any{"metric": "stars", "minGain": 10}, "/v1/engagement-spikes/stars", "data"},
		{"trendshift.list_trending_daily", nil, "/v1/trending/daily", "data"},
		{"trendshift.get_trending_daily_by_date", map[string]any{"date": "2026-01-01"}, "/v1/trending/daily/2026-01-01", "data"},
		{"trendshift.list_trending_weekly", nil, "/v1/trending/weekly", "data"},
		{"trendshift.get_trending_weekly_by_period", map[string]any{"year": 2026, "week": 3}, "/v1/trending/weekly/2026/3", "data"},
		{"trendshift.list_trending_monthly", nil, "/v1/trending/monthly", "data"},
		{"trendshift.get_trending_monthly_by_period", map[string]any{"year": 2026, "month": 2}, "/v1/trending/monthly/2026/2", "data"},
		{"trendshift.list_trending_yearly", nil, "/v1/trending/yearly", "data"},
		{"trendshift.get_trending_yearly_by_period", map[string]any{"year": 2026}, "/v1/trending/yearly/2026", "data"},
		{"trendshift.list_github_trending", nil, "/v1/github-trending", "trend_date"},
		{"trendshift.get_github_trending_by_date", map[string]any{"date": "2026-01-01"}, "/v1/github-trending/2026-01-01", "trend_date"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTrendshiftTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer trendshift-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "trendshift.list_engagement_spikes" && r.URL.Query().Get("min_gain") != "10" {
					t.Errorf("min_gain = %q", r.URL.Query().Get("min_gain"))
				}
				_, _ = w.Write([]byte(`{"data":[],"next_cursor":"cur","trend_date":"2026-01-01","language":"go"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: trendshiftTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %v", tc.wantKey, out)
			}
		})
	}
}

func TestTrendshiftValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTrendshiftTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"trendshift-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trendshift.list_trending_daily", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trendshift.list_engagement_spikes", Credentials: trendshiftTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trendshift.list_engagement_spikes", Credentials: trendshiftTestCredentials,
		Input: map[string]any{"metric": "stars", "minGain": 10, "maxGain": 5},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trendshift.get_trending_weekly_by_period", Credentials: trendshiftTestCredentials, Input: map[string]any{"year": 2026}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trendshift.list_trending_daily", Credentials: trendshiftTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "trendshift-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trendshift.unknown", Credentials: trendshiftTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
