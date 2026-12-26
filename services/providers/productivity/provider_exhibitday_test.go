package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const exhibitdayTestCredentials = `{"apiKey":"secret-exhibitday-key"}`

func newExhibitdayTestExecutor(t *testing.T, handler http.HandlerFunc) *exhibitdayExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewExhibitdayExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestExhibitdayActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
		body   map[string]any
	}{
		{"exhibitday.list_events", map[string]any{"nameContains": "Expo"}, http.MethodGet, "/events/", url.Values{"filter_by_event_name_contains_text": {"Expo"}}, nil},
		{"exhibitday.get_event", map[string]any{"eventId": float64(1)}, http.MethodGet, "/events/info", url.Values{"id": {"1"}}, nil},
		{"exhibitday.create_event", map[string]any{"name": "Expo", "startDate": "2024-01-01", "endDate": "2024-01-02"}, http.MethodPost, "/events/", nil, map[string]any{"name": "Expo", "start_date": "2024-01-01", "end_date": "2024-01-02"}},
		{"exhibitday.update_event", map[string]any{"eventId": float64(1), "starRating": float64(5)}, http.MethodPatch, "/events/", nil, map[string]any{"id": float64(1), "star_rating": float64(5)}},
		{"exhibitday.delete_event", map[string]any{"eventId": float64(1)}, http.MethodDelete, "/events/", url.Values{"id": {"1"}}, nil},
		{"exhibitday.list_tasks", map[string]any{"eventId": float64(1)}, http.MethodGet, "/tasks/", url.Values{"filter_by_event_id": {"1"}}, nil},
		{"exhibitday.get_task", map[string]any{"taskId": float64(2)}, http.MethodGet, "/tasks/info", url.Values{"id": {"2"}}, nil},
		{"exhibitday.create_task", map[string]any{"name": "Call"}, http.MethodPost, "/tasks/", nil, map[string]any{"name": "Call"}},
		{"exhibitday.update_task", map[string]any{"taskId": float64(2), "completed": true}, http.MethodPatch, "/tasks/", nil, map[string]any{"id": float64(2), "is_completed": true}},
		{"exhibitday.delete_task", map[string]any{"taskId": float64(2)}, http.MethodDelete, "/tasks/", url.Values{"id": {"2"}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotKey string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newExhibitdayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("api_key"), r.URL.Query()
				if r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, `{"id":1}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: exhibitdayTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "secret-exhibitday-key" {
				t.Errorf("request = %s %s key=%q, want %s %s", gotMethod, gotPath, gotKey, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if gotQuery.Get(key) != want[0] {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if _, ok := out.(map[string]any)["data"]; !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestExhibitdayValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newExhibitdayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exhibitday.update_event", Input: map[string]any{"eventId": float64(1)}, Credentials: exhibitdayTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exhibitday.get_event", Input: map[string]any{}, Credentials: exhibitdayTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exhibitday.list_events", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exhibitday.unknown", Credentials: exhibitdayTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newExhibitdayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-exhibitday-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exhibitday.list_events", Credentials: exhibitdayTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-exhibitday-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
