package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const guruTestCredentials = `{"apiKey":"guru_secret","username":"admin@example.com"}`

func newGuruTestExecutor(t *testing.T, handler http.HandlerFunc) *guruExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGuruExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGuruActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newGuruTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Basic YWRtaW5AZXhhbXBsZS5jb206Z3VydV9zZWNyZXQ=" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/api/v1/search/query" {
			w.Header().Set("Link", `<https://api.getguru.com/api/v1/search/query?token=next123>; rel="next"`)
			_, _ = io.WriteString(w, `[{"id":"card_1"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"value"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "guru.get_current_identity", Credentials: guruTestCredentials,
	})
	if err != nil || out.(map[string]any)["identity"] == nil {
		t.Fatalf("get_current_identity = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "guru.search_cards", Credentials: guruTestCredentials,
		Input: map[string]any{"q": "onboarding"},
	})
	if err != nil {
		t.Fatalf("search_cards: %v", err)
	}
	links := out.(map[string]any)["links"].(map[string]any)
	if links["nextToken"] != "next123" {
		t.Fatalf("links = %#v", links)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "guru.get_team_stats", Credentials: guruTestCredentials,
		Input: map[string]any{"teamId": "team 1"},
	})
	if err != nil {
		t.Fatalf("get_team_stats: %v", err)
	}
	if len(seen) != 3 || seen[0] != "GET /api/v1/whoami" ||
		!strings.Contains(seen[1], "q=onboarding") || seen[2] != "GET /api/v1/teams/team%201/stats" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestGuruValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newGuruTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"forbidden guru_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "guru.get_card", Credentials: guruTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":"x"}`, `{"apiKey":"x","username":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "guru.get_current_identity", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "guru.get_current_identity", Credentials: guruTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "guru_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "guru.unknown", Credentials: guruTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
