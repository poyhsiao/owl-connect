package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const kaleidoTestCredentials = `{"apiKey":"secret"}`

func newKaleidoTestExecutor(t *testing.T, handler http.HandlerFunc) *KaleidoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &KaleidoExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestKaleidoActions(t *testing.T) {
	t.Parallel()

	executor := newKaleidoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/memberships":
			_, _ = w.Write([]byte(`[{"_id":"m1","org_id":"o1"}]`))
		case "/consortia":
			_, _ = w.Write([]byte(`[{"_id":"c1"}]`))
		case "/consortia/c1":
			_, _ = w.Write([]byte(`{"_id":"c1","name":"Consortium"}`))
		case "/consortia/c1/environments":
			_, _ = w.Write([]byte(`[{"_id":"e1"}]`))
		case "/consortia/c1/environments/e1":
			_, _ = w.Write([]byte(`{"_id":"e1"}`))
		case "/consortia/c1/environments/e1/status":
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
		case "/consortia/c1/environments/e1/nodes":
			_, _ = w.Write([]byte(`[{"_id":"n1"}]`))
		case "/consortia/c1/environments/e1/nodes/n1", "/consortia/c1/environments/e1/nodes/n1/status",
			"/consortia/c1/environments/e1/services", "/consortia/c1/environments/e1/services/s1",
			"/consortia/c1/environments/e1/services/s1/status":
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"kaleido.list_memberships", nil},
		{"kaleido.list_consortia", nil},
		{"kaleido.get_consortium", map[string]any{"consortia_id": "c1"}},
		{"kaleido.list_environments", map[string]any{"consortia_id": "c1"}},
		{"kaleido.get_environment", map[string]any{"consortia_id": "c1", "environment_id": "e1"}},
		{"kaleido.get_environment_status", map[string]any{"consortia_id": "c1", "environment_id": "e1"}},
		{"kaleido.list_nodes", map[string]any{"consortia_id": "c1", "environment_id": "e1"}},
		{"kaleido.get_node", map[string]any{"consortia_id": "c1", "environment_id": "e1", "node_id": "n1"}},
		{"kaleido.get_node_status", map[string]any{"consortia_id": "c1", "environment_id": "e1", "node_id": "n1"}},
		{"kaleido.list_services", map[string]any{"consortia_id": "c1", "environment_id": "e1"}},
		{"kaleido.get_service", map[string]any{"consortia_id": "c1", "environment_id": "e1", "service_id": "s1"}},
		{"kaleido.get_service_status", map[string]any{"consortia_id": "c1", "environment_id": "e1", "service_id": "s1"}},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: kaleidoTestCredentials, Input: test.input,
		})
		if err != nil || out == nil {
			t.Fatalf("%s = %#v, %v", test.action, out, err)
		}
	}
}

func TestKaleidoValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newKaleidoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorMessage":"secret denied"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaleido.get_consortium", Credentials: kaleidoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaleido.get_environment", Credentials: kaleidoTestCredentials,
		Input: map[string]any{"consortia_id": "c1", "environment_id": "../etc"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaleido.list_consortia", Credentials: `{"apiKey":"secret","baseUrl":"https://evil.test/api/v1"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "kaleido.list_consortia", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaleido.list_consortia", Credentials: kaleidoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaleido.unknown", Credentials: kaleidoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
