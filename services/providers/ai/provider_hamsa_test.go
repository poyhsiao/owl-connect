package ai

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const hamsaTestCredentials = `{"apiKey":"secret"}`

func newHamsaTestExecutor(t *testing.T, handler http.HandlerFunc) *HamsaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &HamsaExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestHamsaActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		query   map[string][]string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "get project",
			action:  "hamsa.get_project",
			path:    "/v1/projects/by-api-key",
			payload: `{"data":{"id":"p1","name":"Project"}}`,
			check: func(t *testing.T, out map[string]any) {
				if project := out["project"].(map[string]any); project["id"] != "p1" {
					t.Errorf("project = %#v", project)
				}
			},
		},
		{
			name:   "list voice agents",
			action: "hamsa.list_voice_agents",
			input: map[string]any{
				"page": 2, "pageSize": 5, "search": "bot", "sortOrder": "asc",
				"types": []any{"outbound"}, "languages": []any{"en", "zh"},
			},
			path: "/v2/voice-agents",
			query: map[string][]string{
				"skip": {"2"}, "take": {"5"}, "search": {"bot"}, "sortField": {"createdAt"}, "sortOrder": {"asc"},
				"type": {"outbound"}, "language": {"en", "zh"},
			},
			payload: `{"data":{"total":10,"filtered":5,"voiceAgents":[{"id":"v1"}]}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["total"] != float64(10) || out["filtered"] != float64(5) {
					t.Errorf("output = %#v", out)
				}
			},
		},
		{
			name:    "get voice agent",
			action:  "hamsa.get_voice_agent",
			input:   map[string]any{"voiceAgentId": "v1"},
			path:    "/v2/voice-agents/v1",
			payload: `{"data":{"id":"v1","name":"Agent"}}`,
			check: func(t *testing.T, out map[string]any) {
				if agent := out["voiceAgent"].(map[string]any); agent["name"] != "Agent" {
					t.Errorf("voiceAgent = %#v", agent)
				}
			},
		},
		{
			name:   "list tts voices",
			action: "hamsa.list_tts_voices",
			input: map[string]any{
				"projectId": "p1", "source": "jobs", "recentlyUsed": true, "favourite": false,
				"genders": []any{"male"}, "languages": []any{"en"}, "styles": []any{"narrator"}, "dialectIds": []any{"d1"},
			},
			path: "/v2/tts/voices",
			query: map[string][]string{
				"projectId": {"p1"}, "source": {"jobs"}, "page": {"1"}, "perPage": {"10"},
				"recentlyUsed": {"true"}, "favourite": {"false"},
				"gender": {"male"}, "language": {"en"}, "style": {"narrator"}, "dialectId": {"d1"},
			},
			payload: `{"data":{"voices":[{"id":"voice1"}],"totalPages":3,"page":1,"totalCount":12}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["totalPages"] != float64(3) || out["totalCount"] != float64(12) {
					t.Errorf("output = %#v", out)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newHamsaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Token secret" {
					t.Errorf("Authorization = %q", got)
				}
				for name, want := range test.query {
					if got := r.URL.Query()[name]; !sameStrings(got, want) {
						t.Errorf("query %s = %#v, want %#v", name, got, want)
					}
				}
				_, _ = w.Write([]byte(test.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: hamsaTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			test.check(t, out.(map[string]any))
		})
	}
}

func sameStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}

	return true
}

func TestHamsaErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"message":"bad"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"data":null}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newHamsaTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "hamsa.get_project",
				Credentials: hamsaTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestHamsaCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newHamsaTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "hamsa.get_project",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestHamsaUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newHamsaTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hamsa.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
