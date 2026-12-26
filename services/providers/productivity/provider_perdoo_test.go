package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const perdooTestCredentials = `{"apiKey":"perdoosecret"}`

func newPerdooTestExecutor(t *testing.T, handler http.HandlerFunc) *perdooExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPerdooExecutor()
	executor.client, executor.url = server.Client(), server.URL
	return executor
}

func TestPerdooActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		action        string
		input         map[string]any
		wantOperation string
		response      string
	}{
		{"execute graphql", "perdoo.execute_graphql", map[string]any{"query": "{ me { id } }"}, "", `{"data":{"me":{"id":"u1"}}}`},
		{"list goals", "perdoo.list_goals", map[string]any{"first": 10}, "ListPerdooGoals", `{"data":{"goals":{"edges":[{"cursor":"c1","node":{"id":"g1"}}],"pageInfo":{"hasNextPage":false},"totalCount":1,"edgeCount":1}}}`},
		{"get goal", "perdoo.get_goal", map[string]any{"id": "g1"}, "GetPerdooGoal", `{"data":{"goal":{"id":"g1"}}}`},
		{"upsert commit", "perdoo.upsert_commit", map[string]any{"goalId": "g1", "value": 5}, "UpsertPerdooCommit", `{"data":{"upsertCommit":{"commit":{"id":"c1"},"errors":[]}}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPerdooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("method = %s", r.Method)
				}
				if r.Header.Get("Authorization") != "Bearer perdoosecret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if tc.wantOperation != "" && body["operationName"] != tc.wantOperation {
					t.Errorf("operationName = %v, want %s", body["operationName"], tc.wantOperation)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: perdooTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if result == nil {
				t.Fatal("nil result")
			}
		})
	}
}

func TestPerdooValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPerdooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"message":"unauthorized perdoosecret"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perdoo.get_goal", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perdoo.get_goal", Credentials: perdooTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perdoo.upsert_commit", Credentials: perdooTestCredentials, Input: map[string]any{"goalId": "g1", "kpiId": "k1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perdoo.unknown", Credentials: perdooTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perdoo.get_goal", Credentials: perdooTestCredentials, Input: map[string]any{"id": "g1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "perdoosecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	graphql := newPerdooTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"Unauthorized token"}]}`))
	})
	_, err = graphql.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perdoo.get_goal", Credentials: perdooTestCredentials, Input: map[string]any{"id": "g1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
