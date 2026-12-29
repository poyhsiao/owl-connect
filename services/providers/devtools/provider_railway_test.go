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

const railwayTestCredentials = `{"apiKey":"railway-secret"}`

func newRailwayTestExecutor(t *testing.T, handler http.HandlerFunc) *railwayExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRailwayExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRailwayActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action        string
		input         map[string]any
		credentials   string
		wantQueryPart string
		wantVariables map[string]any
		wantResponse  string
	}{
		{
			action: "railway.list_projects", credentials: railwayTestCredentials,
			wantQueryPart: "query projects",
			wantResponse:  `{"data":{"projects":{"edges":[{"node":{"id":"p1","name":"app"}}]}}}`,
		},
		{
			action: "railway.list_projects", credentials: `{"apiKey":"railway-secret","workspaceId":"ws1"}`,
			wantQueryPart: "workspaceProjects($workspaceId: String!)",
			wantVariables: map[string]any{"workspaceId": "ws1"},
			wantResponse:  `{"data":{"projects":{"edges":[]}}}`,
		},
		{
			action: "railway.get_project", input: map[string]any{"projectId": "p1"},
			wantQueryPart: "query project($id: String!)",
			wantVariables: map[string]any{"id": "p1"},
			wantResponse:  `{"data":{"project":{"id":"p1","name":"app"}}}`,
		},
		{
			action: "railway.get_service_instance", input: map[string]any{"serviceId": "s1", "environmentId": "e1"},
			wantQueryPart: "query serviceInstance",
			wantVariables: map[string]any{"serviceId": "s1", "environmentId": "e1"},
			wantResponse:  `{"data":{"serviceInstance":{"id":"si1"}}}`,
		},
		{
			action: "railway.list_deployments", input: map[string]any{"projectId": "p1", "serviceId": "s1", "environmentId": "e1", "limit": 5},
			wantQueryPart: "query deployments",
			wantVariables: map[string]any{"first": float64(5), "input": map[string]any{"projectId": "p1", "serviceId": "s1", "environmentId": "e1"}},
			wantResponse:  `{"data":{"deployments":{"edges":[{"node":{"id":"d1"}}]}}}`,
		},
		{
			action: "railway.get_deployment", input: map[string]any{"deploymentId": "d1"},
			wantQueryPart: "query deployment($id: String!)",
			wantVariables: map[string]any{"id": "d1"},
			wantResponse:  `{"data":{"deployment":{"id":"d1","status":"SUCCESS"}}}`,
		},
		{
			action: "railway.get_deployment_logs", input: map[string]any{"deploymentId": "d1", "limit": 10, "filter": "error"},
			wantQueryPart: "query deploymentLogs",
			wantVariables: map[string]any{"deploymentId": "d1", "limit": float64(10), "filter": "error"},
			wantResponse:  `{"data":{"deploymentLogs":[{"message":"ok"}]}}`,
		},
		{
			action: "railway.deploy_service", input: map[string]any{"serviceId": "s1", "environmentId": "e1", "commitSha": "abc"},
			wantQueryPart: "mutation serviceInstanceDeployV2",
			wantVariables: map[string]any{"serviceId": "s1", "environmentId": "e1", "commitSha": "abc"},
			wantResponse:  `{"data":{"serviceInstanceDeployV2":"d2"}}`,
		},
		{
			action: "railway.upsert_variable", input: map[string]any{"projectId": "p1", "environmentId": "e1", "name": "FOO", "value": "bar", "skipDeploys": true},
			wantQueryPart: "mutation variableUpsert",
			wantVariables: map[string]any{"input": map[string]any{"projectId": "p1", "environmentId": "e1", "name": "FOO", "value": "bar", "skipDeploys": true}},
			wantResponse:  `{"data":{"variableUpsert":true}}`,
		},
		{
			action: "railway.rollback_deployment", input: map[string]any{"deploymentId": "d1"},
			wantQueryPart: "mutation deploymentRollback",
			wantVariables: map[string]any{"id": "d1"},
			wantResponse:  `{"data":{"deploymentRollback":{"id":"d3","status":"SUCCESS"}}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action+"_"+tc.wantQueryPart, func(t *testing.T) {
			t.Parallel()
			executor := newRailwayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/graphql/v2" {
					t.Errorf("request = %s %s, want POST /graphql/v2", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer railway-secret" {
					t.Errorf("authorization = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				query, _ := body["query"].(string)
				if !strings.Contains(query, tc.wantQueryPart) {
					t.Errorf("query %q does not contain %q", query, tc.wantQueryPart)
				}
				if tc.wantVariables != nil {
					variables, _ := body["variables"].(map[string]any)
					encoded, _ := json.Marshal(variables)
					wantEncoded, _ := json.Marshal(tc.wantVariables)
					if string(encoded) != string(wantEncoded) {
						t.Errorf("variables = %s, want %s", encoded, wantEncoded)
					}
				}
				_, _ = w.Write([]byte(tc.wantResponse))
			})
			credentials := tc.credentials
			if credentials == "" {
				credentials = railwayTestCredentials
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestRailwayValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRailwayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"invalid railway-secret"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "railway.list_projects", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "railway.get_project", Credentials: railwayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "railway.list_deployments", Credentials: railwayTestCredentials, Input: map[string]any{"projectId": "p1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "railway.upsert_variable", Credentials: railwayTestCredentials, Input: map[string]any{"projectId": "p1", "environmentId": "e1", "name": "A"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "railway.list_projects", Credentials: railwayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "railway-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "railway.unknown", Credentials: railwayTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newRailwayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "railway.list_projects", Credentials: railwayTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
