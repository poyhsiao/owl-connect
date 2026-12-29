package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const taniumTestCredentials = `{"apiKey":"tanium-secret","gatewayUrl":"https://example.taniumcloud.com/plugin/products/gateway/graphql"}`

func newTaniumTestExecutor(t *testing.T, handler http.HandlerFunc) *taniumExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &taniumExecutor{client: server.Client(), gatewayURL: server.URL + "/plugin/products/gateway/graphql"}
}

func TestTaniumExecuteGraphql(t *testing.T) {
	t.Parallel()
	executor := newTaniumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/plugin/products/gateway/graphql" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("session"); got != "tanium-secret" {
			t.Errorf("session = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body["query"] != "query { __typename }" {
			t.Errorf("query = %v", body["query"])
		}
		_, _ = w.Write([]byte(`{"data":{"__typename":"Query"}}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tanium.execute_graphql", Credentials: taniumTestCredentials,
		Input: map[string]any{"query": "query { __typename }", "operationName": "Check"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if record, ok := out.(map[string]any); !ok || record["data"] == nil {
		t.Fatalf("output = %#v", out)
	}
}

func TestTaniumValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTaniumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tanium-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tanium.execute_graphql", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tanium.execute_graphql", Credentials: taniumTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tanium.execute_graphql", Credentials: taniumTestCredentials, Input: map[string]any{"query": "query { __typename }"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tanium-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tanium.unknown", Credentials: taniumTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
