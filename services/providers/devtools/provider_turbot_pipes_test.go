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

const turbotPipesTestCredentials = `{"apiKey":"pipes-secret","userHandle":"alice","workspaceHandle":"ops"}`

func newTurbotPipesTestExecutor(t *testing.T, handler http.HandlerFunc) *turbotPipesExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTurbotPipesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTurbotPipesExecuteQuery(t *testing.T) {
	t.Parallel()

	executor := newTurbotPipesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/user/alice/workspace/ops/query" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("authorization"); got != "Bearer pipes-secret" {
			t.Errorf("authorization = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["sql"] != "select 1" {
			t.Errorf("body = %v, %v", body, err)
		}
		_, _ = w.Write([]byte(`{"rows":[{"ok":1}],"row_count":1,"columns":[{"name":"ok","type":"int"}],"meta":{"duration":1}}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "turbot_pipes.execute_query", Credentials: turbotPipesTestCredentials,
		Input: map[string]any{"sql": "select 1"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	record := out.(map[string]any)
	if record["rowCount"] != 1 || len(record["rows"].([]any)) != 1 || len(record["columns"].([]any)) != 1 {
		t.Fatalf("output = %v", record)
	}
}

func TestTurbotPipesValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTurbotPipesTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"pipes-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turbot_pipes.execute_query", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turbot_pipes.execute_query", Credentials: `{"apiKey":"pipes-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turbot_pipes.execute_query", Credentials: turbotPipesTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turbot_pipes.execute_query", Credentials: turbotPipesTestCredentials, Input: map[string]any{"sql": "select 1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pipes-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turbot_pipes.unknown", Credentials: turbotPipesTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
