package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newBalldontlieWorldCupTestExecutor(t *testing.T, handler http.HandlerFunc) *balldontlieWorldCupExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBalldontlieWorldCupExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

const balldontlieTestCredentials = `{"apiKey":"secret"}`

func TestBalldontlieWorldCupActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var query url.Values
	executor := newBalldontlieWorldCupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, query = r.Header.Get("Authorization"), r.URL.Query()
		switch r.URL.Path {
		case "/matches/5":
			_, _ = io.WriteString(w, `{"data":{"id":5,"home_team":"A"}}`)
		case "/teams", "/matches", "/group_standings", "/stadiums":
			_, _ = io.WriteString(w, `{"data":[{"id":1}],"meta":{"current_page":1,"next_page":null,"per_page":10}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "balldontlie_worldcup.list_teams", Credentials: balldontlieTestCredentials,
		Input: map[string]any{"season": float64(2026), "page": float64(1), "perPage": float64(10)},
	})
	if err != nil {
		t.Fatalf("list_teams: %v", err)
	}
	if authorization != "secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if query.Get("seasons[]") != "2026" || query.Get("page") != "1" || query.Get("per_page") != "10" {
		t.Fatalf("query = %#v", query)
	}
	teams := out.(map[string]any)["teams"].([]any)
	if len(teams) != 1 || out.(map[string]any)["meta"].(map[string]any)["current_page"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "balldontlie_worldcup.list_matches", Credentials: balldontlieTestCredentials,
		Input: map[string]any{"season": float64(2026), "teamId": float64(4)},
	})
	if err != nil {
		t.Fatalf("list_matches: %v", err)
	}
	if query.Get("team_id") != "4" {
		t.Fatalf("matches query = %#v", query)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "balldontlie_worldcup.get_match", Credentials: balldontlieTestCredentials,
		Input: map[string]any{"matchId": float64(5)},
	})
	if err != nil {
		t.Fatalf("get_match: %v", err)
	}
	if out.(map[string]any)["match"].(map[string]any)["id"] != float64(5) {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "balldontlie_worldcup.list_stadiums", Credentials: balldontlieTestCredentials,
		Input: map[string]any{"matchIds": []any{float64(1), float64(2)}, "statuses": []any{"healthy"}, "search": " Camp Nou "},
	})
	if err != nil {
		t.Fatalf("list_stadiums: %v", err)
	}
	if query.Get("search") != "Camp Nou" || len(query["match_ids[]"]) != 2 || query["statuses[]"][0] != "healthy" {
		t.Fatalf("filter query = %#v", query)
	}
}

func TestBalldontlieWorldCupInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBalldontlieWorldCupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, input := range []map[string]any{{}, {"matchId": float64(0)}, {"matchId": "5"}} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "balldontlie_worldcup.get_match", Credentials: balldontlieTestCredentials, Input: input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBalldontlieWorldCupUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"unauthorized", http.StatusUnauthorized, `{"message":"key"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBalldontlieWorldCupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "balldontlie_worldcup.list_teams", Credentials: balldontlieTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBalldontlieWorldCupCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBalldontlieWorldCupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "balldontlie_worldcup.list_teams", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBalldontlieWorldCupUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBalldontlieWorldCupExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "balldontlie_worldcup.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestBalldontlieWorldCupProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := NewBalldontlieWorldCupProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/teams", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
