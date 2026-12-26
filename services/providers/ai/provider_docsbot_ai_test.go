package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const docsbotAICredentials = `{"apiKey":"docsbot-secret"}`

func newDocsbotAITestExecutor(t *testing.T, handler http.HandlerFunc) *DocsbotAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DocsbotAIExecutor{Client: server.Client(), AdminBaseURL: server.URL + "/admin", APIBaseURL: server.URL + "/api"}
}

func TestDocsbotAIActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		body    string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "list teams",
			action:  "docsbot_ai.list_teams",
			method:  http.MethodGet,
			path:    "/admin/teams",
			payload: `[{"id":"t1","name":"Support","createdAt":"2026-01-01","status":"active","botCount":2}]`,
			check: func(t *testing.T, out map[string]any) {
				teams := out["teams"].([]any)
				if len(teams) != 1 || teams[0].(map[string]any)["id"] != "t1" || teams[0].(map[string]any)["botCount"] != float64(2) {
					t.Fatalf("teams = %#v", teams)
				}
				if _, ok := teams[0].(map[string]any)["raw"].(map[string]any); !ok {
					t.Fatalf("missing raw team")
				}
			},
		},
		{
			name:    "get team",
			action:  "docsbot_ai.get_team",
			input:   map[string]any{"teamId": "t1"},
			method:  http.MethodGet,
			path:    "/admin/teams/t1",
			payload: `{"id":"t1","name":"Support","questionCount":12}`,
			check: func(t *testing.T, out map[string]any) {
				if team := out["team"].(map[string]any); team["questionCount"] != float64(12) || team["pageCount"] != nil {
					t.Fatalf("team = %#v", team)
				}
			},
		},
		{
			name:    "list bots",
			action:  "docsbot_ai.list_bots",
			input:   map[string]any{"teamId": "t/1"},
			method:  http.MethodGet,
			path:    "/admin/teams/t%2F1/bots",
			payload: `[{"id":"b1","name":"Docs","privacy":"public"}]`,
			check: func(t *testing.T, out map[string]any) {
				bots := out["bots"].([]any)
				if len(bots) != 1 || bots[0].(map[string]any)["privacy"] != "public" {
					t.Fatalf("bots = %#v", bots)
				}
			},
		},
		{
			name:    "get bot",
			action:  "docsbot_ai.get_bot",
			input:   map[string]any{"teamId": "t1", "botId": "b1"},
			method:  http.MethodGet,
			path:    "/admin/teams/t1/bots/b1",
			payload: `{"id":"b1","name":"Docs","model":"gpt-4o"}`,
			check: func(t *testing.T, out map[string]any) {
				if bot := out["bot"].(map[string]any); bot["model"] != "gpt-4o" {
					t.Fatalf("bot = %#v", bot)
				}
			},
		},
		{
			name:   "semantic search",
			action: "docsbot_ai.semantic_search",
			input: map[string]any{
				"teamId": "t1", "botId": "b1", "query": "reset password", "top_k": 3,
				"autocut": true, "alpha": 0.5, "use_glossary": true, "tags": []any{"howto"}, "include_untagged": false,
			},
			method:  http.MethodPost,
			path:    "/api/teams/t1/bots/b1/search",
			body:    `{"query":"reset password","top_k":3,"autocut":true,"alpha":0.5,"use_glossary":true,"tags":["howto"],"include_untagged":false}`,
			payload: `[{"title":"Reset","url":"https://example.com/reset","fileId":"f1","page":2,"content":"Click reset"}]`,
			check: func(t *testing.T, out map[string]any) {
				results := out["results"].([]any)
				if len(results) != 1 || results[0].(map[string]any)["page"] != float64(2) {
					t.Fatalf("results = %#v", results)
				}
			},
		},
		{
			name:    "fetch document",
			action:  "docsbot_ai.fetch_document",
			input:   map[string]any{"teamId": "t1", "botId": "b1", "fileId": "f1"},
			method:  http.MethodPost,
			path:    "/api/teams/t1/bots/b1/fetch",
			body:    `{"file_id":"f1"}`,
			payload: `{"title":"Reset","fileId":"f1","page":1,"content":"Full document"}`,
			check: func(t *testing.T, out map[string]any) {
				if doc := out["document"].(map[string]any); doc["content"] != "Full document" {
					t.Fatalf("document = %#v", doc)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocsbotAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), tc.method, tc.path)
				}
				if r.Header.Get("Authorization") != "Bearer docsbot-secret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				if tc.body != "" {
					var got, want any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Fatal(err)
					}
					gotJSON, _ := json.Marshal(got)
					wantJSON, _ := json.Marshal(want)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: docsbotAICredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDocsbotAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDocsbotAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/admin/teams":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down docsbot-secret"}`))
		case "/admin/teams/t1":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad docsbot-secret"}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`not json`))
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"docsbot_ai.get_team", nil},
		{"docsbot_ai.list_bots", map[string]any{"teamId": ""}},
		{"docsbot_ai.get_bot", map[string]any{"teamId": "t1"}},
		{"docsbot_ai.semantic_search", map[string]any{"teamId": "t1", "botId": "b1"}},
		{"docsbot_ai.semantic_search", map[string]any{"teamId": "t1", "botId": "b1", "query": "q", "alpha": 2}},
		{"docsbot_ai.semantic_search", map[string]any{"teamId": "t1", "botId": "b1", "query": "q", "top_k": 0}},
		{"docsbot_ai.fetch_document", map[string]any{"teamId": "t1", "botId": "b1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: docsbotAICredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "docsbot_ai.list_teams", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsbot_ai.list_teams", Credentials: docsbotAICredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "docsbot-secret") {
		t.Fatalf("secret leaked in rate limit error: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsbot_ai.get_team", Credentials: docsbotAICredentials, Input: map[string]any{"teamId": "t1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "docsbot-secret") {
		t.Fatalf("secret leaked in provider error: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsbot_ai.get_bot", Credentials: docsbotAICredentials,
		Input: map[string]any{"teamId": "t1", "botId": "b1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "docsbot_ai.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
