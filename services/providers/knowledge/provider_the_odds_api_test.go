package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theOddsAPITestCredentials = `{"apiKey":"odds-secret"}`

func newTheOddsAPITestExecutor(t *testing.T, handler http.HandlerFunc) *theOddsAPIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheOddsAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheOddsAPIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
		wantKey   string
	}{
		{action: "the_odds_api.list_sports", input: map[string]any{"all": true}, wantPath: "/sports", wantQuery: map[string]string{"all": "true", "apiKey": "odds-secret"}, response: `[{"key":"soccer"}]`, wantKey: "sports"},
		{action: "the_odds_api.get_odds", input: map[string]any{"sport": "soccer", "regions": []any{"us", "uk"}}, wantPath: "/sports/soccer/odds", wantQuery: map[string]string{"regions": "us,uk"}, response: `[]`, wantKey: "odds"},
		{action: "the_odds_api.get_scores", input: map[string]any{"sport": "soccer"}, wantPath: "/sports/soccer/scores", response: `[]`, wantKey: "scores"},
		{action: "the_odds_api.list_events", input: map[string]any{"sport": "soccer"}, wantPath: "/sports/soccer/events", response: `[]`, wantKey: "events"},
		{action: "the_odds_api.get_event_odds", input: map[string]any{"sport": "soccer", "eventId": "e1"}, wantPath: "/sports/soccer/events/e1/odds", response: `{"id":"e1"}`, wantKey: "eventOdds"},
		{action: "the_odds_api.list_event_markets", input: map[string]any{"sport": "soccer", "eventId": "e1"}, wantPath: "/sports/soccer/events/e1/markets", response: `{"id":"e1"}`, wantKey: "eventMarkets"},
		{action: "the_odds_api.list_participants", input: map[string]any{"sport": "soccer"}, wantPath: "/sports/soccer/participants", response: `[]`, wantKey: "participants"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTheOddsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				w.Header().Set("x-requests-remaining", "42")
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: theOddsAPITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok || object[tc.wantKey] == nil {
				t.Fatalf("output missing %q: %v", tc.wantKey, out)
			}
			quota := object["quota"].(map[string]any)
			if quota["requestsRemaining"] != "42" {
				t.Fatalf("quota = %v", quota)
			}
		})
	}
}

func TestTheOddsAPIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheOddsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"odds-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_odds_api.list_sports", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_odds_api.get_odds", Credentials: theOddsAPITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_odds_api.list_sports", Credentials: theOddsAPITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "odds-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_odds_api.unknown", Credentials: theOddsAPITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
