package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const callinglyTestCredentials = `{"apiKey":"test-key"}`

func newCallinglyTestExecutor(t *testing.T, handler http.HandlerFunc) *callinglyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCallinglyExecutor()
	executor.client, executor.apiURL = server.Client(), server.URL

	return executor
}

func TestCallinglyReadActions(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		action   string
		input    map[string]any
		path     string
		query    map[string]string
		response string
		verify   func(t *testing.T, out any)
	}{
		{
			name: "get_call", action: "callingly.get_call", input: map[string]any{"callId": float64(9)},
			path: "/v1/calls/9", response: `{"id":9}`,
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["call"].(map[string]any)["id"] != float64(9) {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list_calls", action: "callingly.list_calls",
			input: map[string]any{"start": " 2024-01-01 ", "teamId": float64(7), "limit": float64(50), "page": float64(2)},
			path:  "/v1/calls", query: map[string]string{"start": "2024-01-01", "team_id": "7", "limit": "50", "page": "2"},
			response: `{"data":[{"id":1}]}`,
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["data"].([]any)) != 1 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list_leads", action: "callingly.list_leads",
			input: map[string]any{"phone_number": " +1555 ", "accountId": float64(3)},
			path:  "/v1/leads", query: map[string]string{"phone_number": "+1555", "account_id": "3"},
			response: `{"data":[]}`,
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["data"].([]any)) != 0 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get_lead", action: "callingly.get_lead", input: map[string]any{"leadId": float64(4)},
			path: "/v1/leads/4", response: `{"id":4}`,
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["lead"].(map[string]any)["id"] != float64(4) {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list_teams", action: "callingly.list_teams", input: map[string]any{"accountId": float64(2)},
			path: "/v1/teams", query: map[string]string{"account_id": "2"}, response: `{"data":[{"id":2}]}`,
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["data"].([]any)) != 1 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get_team", action: "callingly.get_team", input: map[string]any{"teamId": float64(5)},
			path: "/v1/teams/5", response: `{"id":5}`,
			verify: func(t *testing.T, out any) {
				if out.(map[string]any)["team"].(map[string]any)["id"] != float64(5) {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list_team_agents", action: "callingly.list_team_agents", input: map[string]any{"teamId": float64(5)},
			path: "/v1/teams/5/agents", response: `{"agents":[{"id":1},{"id":2}]}`,
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["agents"].([]any)) != 2 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list_agents", action: "callingly.list_agents", input: map[string]any{"account_id": float64(2)},
			path: "/v1/agents", query: map[string]string{"account_id": "2"}, response: `{"data":[{"id":2}]}`,
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["data"].([]any)) != 1 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get_agent_schedule", action: "callingly.get_agent_schedule", input: map[string]any{"agentId": float64(6)},
			path: "/v1/agents/6/schedule", response: `[{"day":0}]`,
			verify: func(t *testing.T, out any) {
				if len(out.(map[string]any)["schedule"].([]any)) != 1 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			executor := newCallinglyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_, _ = io.WriteString(w, test.response)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: callinglyTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if gotMethod != http.MethodGet || gotPath != test.path {
				t.Fatalf("request = %s %s, want GET %s", gotMethod, gotPath, test.path)
			}
			if gotAuth != "Bearer test-key" {
				t.Fatalf("authorization = %q", gotAuth)
			}
			for key, want := range test.query {
				if got := gotQuery.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			test.verify(t, out)
		})
	}
}

func TestCallinglyCreateCall(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotBody map[string]any
	executor := newCallinglyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":5}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callingly.create_call",
		Input: map[string]any{
			"team_id": float64(2), "first_name": " Ada ", "last_name": "Lovelace", "phone_number": "+1555",
			"email": "ada@example.com", "scheduled_at": "2024-01-01T10:00:00Z",
		},
		Credentials: callinglyTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_call: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/calls" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotBody["team_id"] != float64(2) || gotBody["first_name"] != "Ada" || gotBody["email"] != "ada@example.com" {
		t.Fatalf("body = %#v", gotBody)
	}
	if out.(map[string]any)["call"].(map[string]any)["id"] != float64(5) {
		t.Fatalf("out = %#v", out)
	}
}

func TestCallinglyUpdateLead(t *testing.T) {
	t.Parallel()

	var gotMethod string
	var gotBody map[string]any
	executor := newCallinglyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":3}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "callingly.update_lead",
		Input:       map[string]any{"leadId": float64(3), "status": "open", "result": nil, "is_stopped": float64(1)},
		Credentials: callinglyTestCredentials,
	})
	if err != nil {
		t.Fatalf("update_lead: %v", err)
	}
	if gotMethod != http.MethodPut {
		t.Fatalf("method = %s", gotMethod)
	}
	if result, ok := gotBody["result"]; !ok || result != nil {
		t.Fatalf("body = %#v", gotBody)
	}
	if gotBody["status"] != "open" || gotBody["is_stopped"] != float64(1) {
		t.Fatalf("body = %#v", gotBody)
	}
	if out.(map[string]any)["lead"].(map[string]any)["id"] != float64(3) {
		t.Fatalf("out = %#v", out)
	}
}

func TestCallinglyDeleteLead(t *testing.T) {
	t.Parallel()

	executor := newCallinglyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/v1/leads/8" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"success":true}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callingly.delete_lead", Input: map[string]any{"leadId": float64(8)}, Credentials: callinglyTestCredentials,
	})
	if err != nil {
		t.Fatalf("delete_lead: %v", err)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("out = %#v", out)
	}
}

func TestCallinglyInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newCallinglyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing call id", "callingly.get_call", map[string]any{}},
		{"call id wrong type", "callingly.get_call", map[string]any{"callId": "9"}},
		{"missing team", "callingly.create_call", map[string]any{"first_name": "a", "last_name": "b", "phone_number": "1"}},
		{"missing phone", "callingly.create_call", map[string]any{"team_id": float64(1), "first_name": "a", "last_name": "b"}},
		{"missing lead", "callingly.update_lead", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: callinglyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestCallinglyUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "provider_error", http.StatusBadGateway},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusNotFound},
		{"unprocessable", http.StatusUnprocessableEntity, `{"message":"bad"}`, "provider_error", http.StatusBadRequest},
		{"bad request", http.StatusBadRequest, `{"error_message":"bad"}`, "provider_error", http.StatusBadRequest},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{"payload not object", http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			executor := newCallinglyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "callingly.get_call", Input: map[string]any{"callId": float64(1)}, Credentials: callinglyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestCallinglyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCallinglyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "callingly.get_call", Input: map[string]any{"callId": float64(1)}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCallinglyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewCallinglyExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "callingly.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
