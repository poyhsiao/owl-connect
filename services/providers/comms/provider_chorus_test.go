package comms

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newChorusTestExecutor(t *testing.T, handler http.HandlerFunc) *chorusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)

	return &chorusExecutor{client: server.Client(), baseURL: server.URL}
}

func TestChorusActions(t *testing.T) {
	t.Parallel()

	var lastPath, lastQuery, lastAccept, lastAuthorization string
	executor := newChorusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAccept, lastAuthorization = r.URL.Path, r.URL.RawQuery, r.Header.Get("accept"), r.Header.Get("authorization")
		switch r.URL.Path {
		case "/api/v1/users/me":
			_, _ = io.WriteString(w, `{"data":{"id":"u1","type":"users","attributes":{"email":"a@b.c"}}}`)
		case "/api/v1/teams":
			_, _ = io.WriteString(w, `{"data":[{"id":"t1","type":"teams"},{"id":"t2","type":"teams"}]}`)
		case "/api/v1/teams/t1":
			_, _ = io.WriteString(w, `{"data":{"id":"t1","type":"teams"}}`)
		case "/v3/engagements":
			_, _ = io.WriteString(w, `{"engagements":[{"engagement_id":"e1","subject":"Call"}],"continuation_key":"next"}`)
		case "/api/v1/conversations/c1":
			_, _ = io.WriteString(w, `{"data":{"id":"c1","type":"conversations"}}`)
		case "/api/v1/scorecards":
			_, _ = io.WriteString(w, `{"data":[{"id":"s1","type":"scorecards"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.get_current_user", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if lastPath != "/api/v1/users/me" || lastAccept != "application/vnd.api+json" || lastAuthorization != "secret" {
		t.Fatalf("current user request = %s %s %q %q", lastPath, lastAccept, lastAuthorization, lastQuery)
	}
	if out.(map[string]any)["user"].(map[string]any)["id"] != "u1" {
		t.Fatalf("get_current_user = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.list_teams", Credentials: credentials})
	if err != nil {
		t.Fatalf("list_teams: %v", err)
	}
	if len(out.(map[string]any)["teams"].([]any)) != 2 {
		t.Fatalf("list_teams = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.get_team", Input: map[string]any{"id": "t1"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["team"].(map[string]any)["id"] != "t1" {
		t.Fatalf("get_team = %#v, %v", out, err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "chorus.list_engagements",
		Input: map[string]any{
			"engagementIds": []any{"e1", "e2"},
			"teamIds":       []any{float64(3)},
			"withTrackers":  true,
			"maxDuration":   float64(60),
			"compliance":    "",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_engagements: %v", err)
	}
	if lastQuery != "engagement_id=e1%2Ce2&max_duration=60&team_id=3&with_trackers=true" {
		t.Fatalf("engagements query = %q", lastQuery)
	}
	engagements := out.(map[string]any)
	if engagements["continuationKey"] != "next" || len(engagements["engagements"].([]any)) != 1 {
		t.Fatalf("list_engagements = %#v", engagements)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chorus.get_conversation",
		Input:       map[string]any{"id": "c1", "fields": []any{"status", "name"}, "forceRegeneration": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_conversation: %v", err)
	}
	if lastPath != "/api/v1/conversations/c1" || lastQuery != "fields=status%2Cname&force_regeneration=true" {
		t.Fatalf("conversation request = %s?%s", lastPath, lastQuery)
	}
	if out.(map[string]any)["conversation"].(map[string]any)["id"] != "c1" {
		t.Fatalf("get_conversation = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chorus.list_scorecards",
		Input:       map[string]any{"recipientIds": []any{float64(1), float64(2)}, "pageNumber": float64(1)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_scorecards: %v", err)
	}
	if lastQuery != "filter%5Brecipients%5D=1%2C2&page%5Bnumber%5D=1" {
		t.Fatalf("scorecards query = %q", lastQuery)
	}
	if len(out.(map[string]any)["scorecards"].([]any)) != 1 {
		t.Fatalf("list_scorecards = %#v", out)
	}

	identity, err := executor.QueryIdentity(ctx, credentials)
	if err != nil || identity != "chorus:user:u1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
}

func TestChorusErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := `{"data":{}}`
	executor := newChorusTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"errors":[{"detail":"upstream said no"}]}`)
			return
		}
		_, _ = io.WriteString(w, body)
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chorus.get_team", map[string]any{}},
		{"chorus.get_conversation", map[string]any{}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: test.action, Input: test.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, credential := range []string{"", "not-json", `{"token":"secret"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.get_current_user", Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "provider_error"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.get_current_user", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	body = `not json`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.get_current_user", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	body = `{"data":[]}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.get_current_user", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	body = `{"engagements":"nope"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chorus.list_engagements", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestChorusEmptyErrorsArray(t *testing.T) {
	t.Parallel()

	executor := newChorusTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"errors":[]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "chorus.get_current_user", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestChorusIdentityRejectsCredential(t *testing.T) {
	t.Parallel()

	executor := newChorusTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"errors":[{"detail":"bad token"}]}`)
	})

	_, err := executor.QueryIdentity(context.Background(), `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
