package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const newRelicTestCredentials = `{"apiKey":"newrelic-secret"}`

func newNewRelicTestExecutor(t *testing.T, handler http.HandlerFunc) *newRelicExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNewRelicExecutor()
	executor.client, executor.baseURL, executor.graphQL = server.Client(), server.URL, server.URL+"/graphql"
	return executor
}

func TestNewRelicActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		graph  string
		want   string
	}{
		{"new_relic.get_current_user", nil, http.MethodPost, "/graphql", "", `actor { user { id email name } }`, `{"data":{"actor":{"user":{"id":"1","email":"a@b.com"}}}}`},
		{"new_relic.search_entities", map[string]any{"query": "name = 'App'"}, http.MethodPost, "/graphql", "", `entitySearch(query: "name = 'App'")`, `{"data":{"actor":{"entitySearch":{"query":"name = 'App'","results":{"nextCursor":null,"entities":[]}}}}}`},
		{"new_relic.execute_nrql_query", map[string]any{"accountId": 123, "query": "SELECT count(*) FROM Transaction", "timeout": 30}, http.MethodPost, "/graphql", "", `account(id: 123)`, `{"data":{"actor":{"account":{"nrql":{"results":[]}}}}}`},
		{"new_relic.get_alert_policies", map[string]any{"page": 1, "name": "prod"}, http.MethodGet, "/v2/alerts_policies.json", "filter%5Bname%5D=prod&page=1", "", `{"policies":[{"id":9,"name":"prod"}]}`},
		{"new_relic.create_alert_policy", map[string]any{"name": "prod", "incidentPreference": "PER_POLICY"}, http.MethodPost, "/v2/alerts_policies.json", "", "", `{"policy":{"id":10,"name":"prod"}}`},
		{"new_relic.update_alert_policy", map[string]any{"policyId": 10, "policy": map[string]any{"name": "prod2"}}, http.MethodPut, "/v2/alerts_policies/10.json", "", "", `{"policy":{"id":10,"name":"prod2"}}`},
		{"new_relic.delete_alert_policy", map[string]any{"policyId": 10}, http.MethodDelete, "/v2/alerts_policies/10.json", "", "", `{}`},
		{"new_relic.list_nrql_conditions", map[string]any{"policyId": 10}, http.MethodGet, "/v2/alerts_nrql_conditions/policies/10.json", "", "", `{"nrql_conditions":[]}`},
		{"new_relic.create_nrql_condition", map[string]any{"policyId": 10, "nrqlCondition": map[string]any{"name": "err", "nrql": map[string]any{"query": "SELECT count(*) FROM TransactionError"}}}, http.MethodPost, "/v2/alerts_nrql_conditions/policies/10.json", "", "", `{"nrql_condition":{"id":11,"name":"err"}}`},
		{"new_relic.update_nrql_condition", map[string]any{"conditionId": 11, "nrqlCondition": map[string]any{"name": "err2"}}, http.MethodPut, "/v2/alerts_nrql_conditions/11.json", "", "", `{"nrql_condition":{"id":11,"name":"err2"}}`},
		{"new_relic.delete_nrql_condition", map[string]any{"conditionId": 11}, http.MethodDelete, "/v2/alerts_nrql_conditions/11.json", "", "", `{}`},
		{"new_relic.get_dashboard_entity", map[string]any{"guid": "g1"}, http.MethodPost, "/graphql", "", `entity(guid: "g1")`, `{"data":{"actor":{"entity":{"guid":"g1","name":"Dash"}}}}`},
		{"new_relic.create_dashboard", map[string]any{"accountId": 123, "name": "Dash", "permissions": "PUBLIC_READ", "pages": []any{map[string]any{"name": "P1", "widgets": []any{map[string]any{"title": "W", "visualization": "viz"}}}}}, http.MethodPost, "/graphql", "", `dashboardCreate(accountId: 123`, `{"data":{"dashboardCreate":{"entityResult":{"guid":"g2"}}}}`},
		{"new_relic.update_dashboard", map[string]any{"guid": "g2", "name": "Dash2", "permissions": "PUBLIC_READ", "pages": []any{}}, http.MethodPost, "/graphql", "", `dashboardUpdate(guid: "g2"`, `{"data":{"dashboardUpdate":{"entityResult":{"guid":"g2"}}}}`},
		{"new_relic.delete_dashboard", map[string]any{"guid": "g2"}, http.MethodPost, "/graphql", "", `dashboardDelete(guid: "g2")`, `{"data":{"dashboardDelete":{"status":"DELETED"}}}`},
		{"new_relic.create_dashboard_snapshot_url", map[string]any{"guid": "g2"}, http.MethodPost, "/graphql", "", `dashboardCreateSnapshotURL(guid: "g2")`, `{"data":{"dashboardCreateSnapshotURL":"https://snapshot.example.com"}}`},
		{"new_relic.list_monitors", map[string]any{"query": "name = 'Ping'"}, http.MethodPost, "/graphql", "", `domain = 'SYNTH' AND type = 'MONITOR'`, `{"data":{"actor":{"entitySearch":{"results":{"nextCursor":null,"entities":[]}}}}}`},
		{"new_relic.get_synth_monitor", map[string]any{"guid": "g3"}, http.MethodPost, "/graphql", "", `entity(guid: "g3")`, `{"data":{"actor":{"entity":{"guid":"g3"}}}}`},
		{"new_relic.create_synthetics_simple_monitor", map[string]any{"accountId": 123, "name": "Ping", "uri": "https://example.com", "period": "EVERY_MINUTE", "status": "ENABLED", "locations": map[string]any{"public": []any{"aws:us-east-1"}}}, http.MethodPost, "/graphql", "", `syntheticsCreateSimpleMonitor(accountId: 123`, `{"data":{"syntheticsCreateSimpleMonitor":{"errors":[]}}}`},
		{"new_relic.update_synthetics_simple_monitor", map[string]any{"guid": "g3", "monitor": map[string]any{"name": "Ping2"}}, http.MethodPost, "/graphql", "", `syntheticsUpdateSimpleMonitor(guid: "g3"`, `{"data":{"syntheticsUpdateSimpleMonitor":{"errors":[]}}}`},
		{"new_relic.delete_synthetics_monitor", map[string]any{"guid": "g3"}, http.MethodPost, "/graphql", "", `syntheticsDeleteMonitor(guid: "g3")`, `{"data":{"syntheticsDeleteMonitor":{"deletedGuid":"g3"}}}`},
		{"new_relic.list_secure_credentials", nil, http.MethodPost, "/graphql", "", `type = 'SECURE_CRED'`, `{"data":{"actor":{"entitySearch":{"results":{"nextCursor":null,"entities":[]}}}}}`},
		{"new_relic.get_secure_credential", map[string]any{"key": "API_TOKEN"}, http.MethodPost, "/graphql", "", `name = 'API_TOKEN'`, `{"data":{"actor":{"entitySearch":{"results":{"entities":[{"name":"API_TOKEN"}]}}}}}`},
		{"new_relic.create_secure_credential", map[string]any{"accountId": 123, "key": "API_TOKEN", "value": "v"}, http.MethodPost, "/graphql", "", `syntheticsCreateSecureCredential(`, `{"data":{"syntheticsCreateSecureCredential":{"errors":[]}}}`},
		{"new_relic.update_secure_credential", map[string]any{"accountId": 123, "key": "API_TOKEN", "value": "v2"}, http.MethodPost, "/graphql", "", `syntheticsUpdateSecureCredential(`, `{"data":{"syntheticsUpdateSecureCredential":{"errors":[]}}}`},
		{"new_relic.delete_secure_credential", map[string]any{"accountId": 123, "key": "API_TOKEN"}, http.MethodPost, "/graphql", "", `syntheticsDeleteSecureCredential(`, `{"data":{"syntheticsDeleteSecureCredential":{"errors":[]}}}`},
		{"new_relic.create_deployment_marker", map[string]any{"entityGuid": "g1", "version": "1.0", "deploymentType": "SHIP"}, http.MethodPost, "/graphql", "", `changeTrackingCreateDeployment(deployment: {`, `{"data":{"changeTrackingCreateDeployment":{"deploymentId":7}}}`},
		{"new_relic.list_deployments", map[string]any{"applicationId": 42, "page": 2}, http.MethodGet, "/v2/applications/42/deployments.json", "page=2", "", `{"deployments":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNewRelicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Api-Key") != "newrelic-secret" && r.Header.Get("X-Api-Key") != "newrelic-secret" {
					t.Errorf("missing new relic api key header")
				}
				if tc.graph != "" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					gql, _ := body["query"].(string)
					if !strings.Contains(gql, tc.graph) {
						t.Errorf("graphql = %q, want substring %q", gql, tc.graph)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.want))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: newRelicTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNewRelicValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNewRelicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"newrelic-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"new_relic.execute_nrql_query", map[string]any{"accountId": 123}},
		{"new_relic.create_alert_policy", map[string]any{}},
		{"new_relic.update_alert_policy", map[string]any{"policyId": 1}},
		{"new_relic.update_nrql_condition", map[string]any{"conditionId": 1, "nrqlCondition": map[string]any{}}},
		{"new_relic.create_dashboard", map[string]any{"accountId": 123, "name": "D", "permissions": "bad", "pages": []any{}}},
		{"new_relic.create_deployment_marker", map[string]any{"entityGuid": "g", "version": "1", "deploymentType": "bad"}},
		{"new_relic.list_deployments", map[string]any{}},
	}
	for _, tc := range invalid {
		t.Run(tc.action, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: newRelicTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
		})
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "new_relic.get_current_user", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "new_relic.get_current_user", Credentials: newRelicTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "newrelic-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "new_relic.unknown", Credentials: newRelicTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNewRelicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "new_relic.get_current_user", Credentials: newRelicTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
