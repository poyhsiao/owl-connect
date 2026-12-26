package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const kandjiTestCredentials = `{"apiKey":"secret","apiUrl":"https://acme.api.kandji.io"}`

func newKandjiTestExecutor(t *testing.T, handler http.HandlerFunc) *KandjiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &KandjiExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestKandjiActions(t *testing.T) {
	t.Parallel()

	executor := newKandjiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/v1/blueprints":
			if r.URL.Query().Get("name") != "Standard" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"count":1,"next":null,"previous":null,"results":[{"id":"b1","name":"Standard","computers_count":3}]}`))
		case "/api/v1/blueprints/b1":
			_, _ = w.Write([]byte(`{"id":"b1","name":"Standard"}`))
		case "/api/v1/users":
			_, _ = w.Write([]byte(`{"next":null,"previous":null,"results":[{"id":"u1","email":"ada@example.test","active":true}]}`))
		case "/api/v1/users/u1":
			_, _ = w.Write([]byte(`{"id":"u1","email":"ada@example.test"}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kandji.list_blueprints", Credentials: kandjiTestCredentials,
		Input: map[string]any{"name": "Standard"},
	})
	if err != nil || out.(map[string]any)["count"] != float64(1) {
		t.Fatalf("list_blueprints = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kandji.get_blueprint", Credentials: kandjiTestCredentials, Input: map[string]any{"blueprintId": "b1"},
	})
	if err != nil || out.(map[string]any)["blueprint"].(map[string]any)["id"] != "b1" {
		t.Fatalf("get_blueprint = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kandji.list_users", Credentials: kandjiTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["users"].([]any)) != 1 {
		t.Fatalf("list_users = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kandji.get_user", Credentials: kandjiTestCredentials, Input: map[string]any{"userId": "u1"},
	})
	if err != nil || out.(map[string]any)["user"].(map[string]any)["email"] != "ada@example.test" {
		t.Fatalf("get_user = %#v, %v", out, err)
	}
}

func TestKandjiValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newKandjiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"secret throttled"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "kandji.get_blueprint", Credentials: kandjiTestCredentials},
		{ActionID: "kandji.get_user", Credentials: kandjiTestCredentials, Input: map[string]any{"userId": "../etc"}},
		{ActionID: "kandji.list_blueprints", Credentials: `{"apiKey":"secret","apiUrl":"https://evil.test"}`, Input: map[string]any{"idIn": []any{"a"}}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":"secret"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "kandji.list_users", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kandji.list_users", Credentials: kandjiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kandji.unknown", Credentials: kandjiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
