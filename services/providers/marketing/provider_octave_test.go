package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const octaveTestCredentials = `{"apiKey":"octave-secret"}`

func newOctaveTestExecutor(t *testing.T, handler http.HandlerFunc) *octaveExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOctaveExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOctaveActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
	}{
		{"octave.validate_api_key", nil, http.MethodGet, "/api/v2/api-key/validate", "", nil},
		{"octave.list_agent_types", nil, http.MethodGet, "/api/v2/agents/types", "", nil},
		{"octave.list_languages", nil, http.MethodGet, "/api/v2/agents/languages", "", nil},
		{"octave.list_agents", map[string]any{"type": "PROSPECTOR", "limit": 5}, http.MethodGet, "/api/v2/agents/list", "limit=5&type=PROSPECTOR", nil},
		{"octave.get_agent", map[string]any{"oId": "A1"}, http.MethodGet, "/api/v2/agents/get", "oId=A1", nil},
		{"octave.run_enrich_company_agent", map[string]any{"agentOId": "A1", "companyDomain": "acme.com"}, http.MethodPost, "/api/v2/agents/enrich-company/run", "", map[string]any{"agentOId": "A1", "companyDomain": "acme.com"}},
		{"octave.run_enrich_person_agent", map[string]any{"agentOId": "A1", "email": "ada@acme.com"}, http.MethodPost, "/api/v2/agents/enrich-person/run", "", map[string]any{"agentOId": "A1", "email": "ada@acme.com"}},
		{"octave.run_qualify_company_agent", map[string]any{"agentOId": "A1"}, http.MethodPost, "/api/v2/agents/qualify-company/run", "", map[string]any{"agentOId": "A1"}},
		{"octave.run_qualify_person_agent", map[string]any{"agentOId": "A1"}, http.MethodPost, "/api/v2/agents/qualify-person/run", "", map[string]any{"agentOId": "A1"}},
		{"octave.run_call_prep_agent", map[string]any{"agentOId": "A1"}, http.MethodPost, "/api/v2/agents/call-prep/run", "", map[string]any{"agentOId": "A1"}},
		{"octave.run_context_agent", map[string]any{"agentOId": "A1", "query": "find"}, http.MethodPost, "/api/v2/agents/context/run", "", map[string]any{"agentOId": "A1", "query": "find"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOctaveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("api_key") != "octave-secret" {
					t.Errorf("api_key = %q", r.Header.Get("api_key"))
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"_metadata":{"requestId":"req1"},"valid":true,"data":{"id":"A1"},"hasNext":false,"total":1,"found":true}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: octaveTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOctaveValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOctaveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"octave-secret invalid"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"octave.get_agent", nil},
		{"octave.list_agents", map[string]any{"type": "UNKNOWN"}},
		{"octave.list_agents", map[string]any{"limit": 0}},
		{"octave.list_agents", map[string]any{"offset": -1}},
		{"octave.run_context_agent", nil},
		{"octave.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: octaveTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "octave.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "octave.validate_api_key",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "octave.validate_api_key",
		Credentials: octaveTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "octave-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
