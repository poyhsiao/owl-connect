package marketing

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mixpanelTestCredentials = `{"apiKey":"mixpanel-secret","serviceAccountUsername":"svc","projectId":"1234567"}`

func newMixpanelTestExecutor(t *testing.T, handler http.HandlerFunc) *mixpanelExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMixpanelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.exportBaseURL = server.URL

	return executor
}

func TestMixpanelActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, query, body string
		input                             map[string]any
	}{
		{"mixpanel.list_saved_cohorts", http.MethodPost, "/api/query/cohorts/list", "project_id=1234567", "", map[string]any{}},
		{"mixpanel.list_funnels", http.MethodGet, "/api/query/funnels/list", "project_id=1234567", "", map[string]any{}},
		{"mixpanel.query_funnel", http.MethodGet, "/api/query/funnels", "from_date=2025-01-01&funnel_id=9&project_id=1234567&to_date=2025-02-01", "", map[string]any{"funnel_id": 9, "from_date": "2025-01-01", "to_date": "2025-02-01"}},
		{"mixpanel.query_retention_report", http.MethodGet, "/api/query/retention", "from_date=2025-01-01&project_id=1234567&to_date=2025-02-01", "", map[string]any{"from_date": "2025-01-01", "to_date": "2025-02-01"}},
		{"mixpanel.query_frequency_report", http.MethodGet, "/api/query/retention/addiction", "addiction_unit=day&from_date=2025-01-01&project_id=1234567&to_date=2025-02-01&unit=day", "", map[string]any{"from_date": "2025-01-01", "to_date": "2025-02-01", "unit": "day", "addiction_unit": "day"}},
		{"mixpanel.query_numeric_sum", http.MethodGet, "/api/query/segmentation/sum", "event=%5B%22purchase%22%5D&from_date=2025-01-01&on=amount&project_id=1234567&to_date=2025-02-01", "", map[string]any{"event": "purchase", "from_date": "2025-01-01", "to_date": "2025-02-01", "on": "amount"}},
		{"mixpanel.query_numeric_average", http.MethodGet, "/api/query/segmentation/average", "event=%5B%22purchase%22%5D&from_date=2025-01-01&on=amount&project_id=1234567&to_date=2025-02-01", "", map[string]any{"event": "purchase", "from_date": "2025-01-01", "to_date": "2025-02-01", "on": "amount"}},
		{"mixpanel.query_top_events", http.MethodGet, "/api/query/events/top", "project_id=1234567&type=general", "", map[string]any{"type": "general"}},
		{"mixpanel.query_segmentation_report", http.MethodGet, "/api/query/segmentation", "event=%5B%22purchase%22%5D&from_date=2025-01-01&project_id=1234567&to_date=2025-02-01", "", map[string]any{"event": "purchase", "from_date": "2025-01-01", "to_date": "2025-02-01"}},
		{"mixpanel.query_saved_report", http.MethodGet, "/api/query/insights", "bookmark_id=7&project_id=1234567", "", map[string]any{"bookmark_id": 7}},
		{"mixpanel.query_profiles", http.MethodPost, "/api/query/engage", "project_id=1234567", "distinct_ids=", map[string]any{"distinct_ids": []any{"u1"}}},
		{"mixpanel.profile_event_activity", http.MethodGet, "/api/query/stream/query", "distinct_ids=&from_date=2025-01-01&project_id=1234567&to_date=2025-02-01", "", map[string]any{"distinct_ids": []any{"u1"}, "from_date": "2025-01-01", "to_date": "2025-02-01"}},
		{"mixpanel.export_events", http.MethodGet, "/api/2.0/export", "from_date=2025-01-01&project_id=1234567&to_date=2025-02-01", `{"event":"purchase"}`, map[string]any{"from_date": "2025-01-01", "to_date": "2025-02-01"}},
	}

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("svc:mixpanel-secret"))
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotQuery, gotAuth string
			executor := newMixpanelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotQuery, gotAuth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
<<<<<<< HEAD
				_, _ = io.ReadAll(r.Body)
=======
>>>>>>> integration/implement-spec-github
				if tc.action == "mixpanel.export_events" {
					_, _ = io.WriteString(w, tc.body+"\n")
					return
				}
				_, _ = io.WriteString(w, `{"status":"ok"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mixpanelTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != wantAuth {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for _, pair := range strings.Split(tc.query, "&") {
				if pair == "" {
					continue
				}
				key := strings.SplitN(pair, "=", 2)[0]
				if !strings.Contains(gotQuery, key+"=") {
					t.Errorf("query = %q, missing %s", gotQuery, key)
				}
			}
			if tc.action == "mixpanel.export_events" {
				payload, ok := out.(map[string]any)
				if !ok || payload["event_count"] != float64(1) {
					t.Fatalf("payload = %#v", out)
				}
			}
		})
	}
}

func TestMixpanelValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMixpanelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"denied mixpanel-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixpanel.query_funnel", Input: map[string]any{}, Credentials: mixpanelTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixpanel.list_funnels", Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixpanel.unknown", Credentials: mixpanelTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixpanel.list_funnels", Credentials: mixpanelTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mixpanel-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
