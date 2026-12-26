package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const makeCredentials = `{"apiKey":"make-secret"}`

func newMakeTestExecutor(t *testing.T, handler http.HandlerFunc) *makeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMakeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMakeActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newMakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"authUser":{"id":1},"authorization":{"id":2},"teams":[],"scenarios":[],"scenario":{"id":3},"data":[],"executionId":"e1","status":"started"}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"make.get_current_user", map[string]any{"includeInvitedOrg": true}},
		{"make.get_current_authorization", nil},
		{"make.list_teams", map[string]any{"organizationId": 4, "offset": 0, "limit": 10}},
		{"make.list_scenarios", map[string]any{"teamId": 5}},
		{"make.get_scenario", map[string]any{"scenarioId": 3}},
		{"make.activate_scenario", map[string]any{"scenarioId": 3}},
		{"make.deactivate_scenario", map[string]any{"scenarioId": 3}},
		{"make.run_scenario_once", map[string]any{"scenarioId": 3, "data": map[string]any{"x": 1}}},
		{"make.get_scenario_usage", map[string]any{"scenarioId": 3, "organizationTimezone": true}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: makeCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	if authorization != "Token make-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if calls[0] != "GET /api/v2/users/me?includeInvitedOrg=true" {
		t.Fatalf("get_current_user call = %q", calls[0])
	}
	if bodies["POST /api/v2/scenarios/3/run"]["data"].(map[string]any)["x"] != float64(1) {
		t.Fatalf("run body = %#v", bodies["POST /api/v2/scenarios/3/run"])
	}
	if calls[5] != "POST /api/v2/scenarios/3/start" || calls[6] != "POST /api/v2/scenarios/3/stop" {
		t.Fatalf("state calls = %#v", calls[5:7])
	}
}

func TestMakeValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "make.list_scenarios"},
		{ActionID: "make.list_scenarios", Input: map[string]any{"teamId": 1, "organizationId": 2}},
		{ActionID: "make.get_scenario"},
		{ActionID: "make.activate_scenario", Input: map[string]any{"scenarioId": 0}},
	} {
		request.Credentials = makeCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "make.unknown", Credentials: makeCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	for _, credentials := range []string{
		`{"apiKey":"make-secret","zoneUrl":"https://evil.test"}`,
		`{"apiKey":"make-secret","zoneUrl":"http://eu1.make.com"}`,
	} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "make.list_teams", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestMakeUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"Token make-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "make.list_teams", Credentials: makeCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "make-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
