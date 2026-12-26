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

const collegeFootballDataTestCredentials = `{"apiKey":"cfbd_secret"}`

func newCollegeFootballDataTestExecutor(t *testing.T, handler http.HandlerFunc) *CollegeFootballDataExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCollegeFootballDataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCollegeFootballDataActions(t *testing.T) {
	t.Parallel()

	var uris []string
	var gotAuth string
	executor := newCollegeFootballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/info" {
			_, _ = io.WriteString(w, `{"patronLevel":3,"remainingCalls":100}`)
			return
		}
		_, _ = io.WriteString(w, `[{"id":1,"name":"SEC"}]`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantURI  string
		wantKey  string
	}{
		{"college_football_data.get_info", nil, "/info", "info"},
		{"college_football_data.list_conferences", nil, "/conferences", "conferences"},
		{"college_football_data.list_teams", map[string]any{"year": float64(2025), "conference": "SEC"}, "/teams?conference=SEC&year=2025", "teams"},
		{"college_football_data.list_venues", nil, "/venues", "venues"},
		{"college_football_data.list_games", map[string]any{"year": float64(2025), "week": float64(1)}, "/games?week=1&year=2025", "games"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: collegeFootballDataTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)[tc.wantKey] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
		if uris[len(uris)-1] != tc.wantURI {
			t.Fatalf("%s uri = %q, want %q", tc.actionID, uris[len(uris)-1], tc.wantURI)
		}
	}
	if gotAuth != "Bearer cfbd_secret" {
		t.Fatalf("authorization = %q", gotAuth)
	}
}

func TestCollegeFootballDataErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCollegeFootballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad cfbd_secret"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "college_football_data.get_info", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "college_football_data.list_games", Input: map[string]any{}, Credentials: collegeFootballDataTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "college_football_data.get_info", Credentials: collegeFootballDataTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cfbd_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "college_football_data.list_conferences", Credentials: collegeFootballDataTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
