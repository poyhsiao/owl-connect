package productivity

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const oomolConsoleCredentials = `{"apiKey":"oomol-secret","teamId":"team-1"}`

func newOomolConsoleTestExecutor(t *testing.T, handler http.HandlerFunc) *oomolConsoleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOomolConsoleExecutor()
	executor.client = server.Client()
	executor.apiBaseURL = server.URL
	executor.connectorBaseURL = server.URL
	executor.insightBaseURL = server.URL
	executor.relationControlBaseURL = server.URL

	return executor
}

func oomolConsolePolicy() map[string]any {
	return map[string]any{
		"role::connector-app:app-1": map[string]any{
			"connector": []any{
				map[string]any{
					"app": []any{"app-1"}, "method": "POST", "provider": "github",
					"permissionRules": map[string]any{
						"teamDefault": map[string]any{"actions": []any{"get_repo"}},
						"rules": []any{
							map[string]any{"id": "g1", "name": "Existing", "actions": []any{"get_repo"}},
						},
						"assignments": map[string]any{"u1": "g1"},
					},
				},
			},
		},
	}
}

func TestOomolConsoleActions(t *testing.T) {
	t.Parallel()

	policy := oomolConsolePolicy()
	var createdPolicy map[string]any
	var addMemberBody map[string]any
	executor := newOomolConsoleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer oomol-secret" {
			t.Errorf("missing bearer auth")
		}
		w.Header().Set("ETag", "rev-2")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/me/teams":
			_, _ = io.WriteString(w, `{"teams":[{"id":"team-1","name":"Team","role":"admin"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/teams/team-1":
			_, _ = io.WriteString(w, `{"id":"team-1","name":"Team","role":"admin"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/teams/team-1/members":
			_, _ = io.WriteString(w, `{"members":[{"user_id":"u1","role":"member","name":"Alice"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/teams/team-1/members":
			_ = json.NewDecoder(r.Body).Decode(&addMemberBody)
			_, _ = io.WriteString(w, `{"success":true,"data":{"user_id":"u2"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/balance/available":
			_, _ = io.WriteString(w, `{"items":[{"id":"lot1","sourceType":"credit","serviceScope":"GENERAL","currentCredit":"10.5","originalCredit":"10.5","available":true,"createdAt":1700000000}],"nextToken":null,"total":{"originalCredit":"10.5","currentCredit":"10.5"},"deficit":null}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/stats/billing":
			_, _ = io.WriteString(w, `{"total":{"totalCredit":"2.5"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/stats/metering":
			_, _ = io.WriteString(w, `{"effectiveRange":{"startTime":1,"endTime":2},"dataAsOf":2,"granularity":"daily","items":[],"total":{"eventCount":7},"sourceTotals":{},"subjectTotals":{}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps":
			_, _ = io.WriteString(w, `[{"id":"app-1","service":"github","displayName":"GitHub","alias":null,"accountLabel":null,"status":"active","isDefault":true}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/connections/by-id/app-1":
			_, _ = io.WriteString(w, `{"id":"app-1","service":"github","displayName":"GitHub","alias":null,"accountLabel":null,"status":"active","isDefault":true}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/connections/by-id/app-1/executions":
			_, _ = io.WriteString(w, `{"executions":[{"id":"e1"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/actions":
			_, _ = io.WriteString(w, `[{"name":"get_repo","description":"Get repo","operationType":"read"}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/teams/team-1/app-access":
			w.Header().Set("ETag", "rev-1")
			_ = json.NewEncoder(w).Encode(policy)
		case r.Method == http.MethodPut && r.URL.Path == "/v1/teams/team-1/app-access":
			if r.Header.Get("If-Match") != "rev-1" {
				t.Errorf("If-Match = %q", r.Header.Get("If-Match"))
			}
			w.Header().Set("ETag", "rev-2")
			_ = json.NewDecoder(r.Body).Decode(&createdPolicy)
			_, _ = io.WriteString(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"errorMessage":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"oomol_console.get_current_scope", map[string]any{}},
		{"oomol_console.list_teams", map[string]any{}},
		{"oomol_console.get_team_summary", map[string]any{}},
		{"oomol_console.get_balance", map[string]any{}},
		{"oomol_console.get_billing_summary", map[string]any{"days": 7}},
		{"oomol_console.get_usage_breakdown", map[string]any{"days": 7}},
		{"oomol_console.list_members", map[string]any{}},
		{"oomol_console.list_team_connections", map[string]any{}},
		{"oomol_console.add_member", map[string]any{"userId": "u2"}},
		{"oomol_console.list_connection_executions", map[string]any{"appId": "app-1", "limit": 5, "status": "success"}},
		{"oomol_console.list_connection_permission_groups", map[string]any{"appId": "app-1"}},
		{"oomol_console.update_connection_default_permission_group", map[string]any{"appId": "app-1", "revision": "rev-1", "actionPermission": map[string]any{"mode": "all"}}},
		{"oomol_console.create_connection_permission_group", map[string]any{"appId": "app-1", "revision": "rev-1", "name": "Editors", "memberIds": []any{"u1"}, "actionPermission": map[string]any{"mode": "selected", "actionNames": []any{"get_repo"}}}},
		{"oomol_console.update_connection_permission_group", map[string]any{"appId": "app-1", "revision": "rev-1", "groupId": "g1", "name": "Editors2", "memberIds": []any{"u1"}, "actionPermission": map[string]any{"mode": "none"}}},
		{"oomol_console.delete_connection_permission_group", map[string]any{"appId": "app-1", "revision": "rev-1", "groupId": "g1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: oomolConsoleCredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("%s: %v, out=%v", tc.action, err, out)
			}
		})
	}
	if addMemberBody["user_id"] != "u2" || addMemberBody["role"] != "member" {
		t.Fatalf("add_member body = %v", addMemberBody)
	}
	if createdPolicy == nil {
		t.Fatal("permission PUT not called")
	}
}

func TestOomolConsoleValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOomolConsoleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorMessage":"oomol-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"oomol_console.add_member", map[string]any{}},
		{"oomol_console.list_connection_executions", map[string]any{}},
		{"oomol_console.list_connection_permission_groups", map[string]any{}},
		{"oomol_console.create_connection_permission_group", map[string]any{"appId": "app-1", "revision": "rev-1"}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: oomolConsoleCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "oomol_console.list_teams", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "oomol_console.list_members", Credentials: `{"apiKey":"oomol-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "oomol_console.list_teams", Credentials: oomolConsoleCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "oomol-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "oomol_console.unknown", Credentials: oomolConsoleCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOomolConsoleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errorMessage":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "oomol_console.list_teams", Credentials: oomolConsoleCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
