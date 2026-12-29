package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const kadoaTestCredentials = `{"apiKey":"secret"}`

func newKadoaTestExecutor(t *testing.T, handler http.HandlerFunc) *KadoaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &KadoaExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestKadoaActions(t *testing.T) {
	t.Parallel()

	executor := newKadoaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Errorf("x-api-key = %q", got)
		}
		switch r.URL.Path {
		case "/v4/workflows":
			if r.URL.Query().Get("limit") != "2" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"w1"}]}`))
		case "/v4/workflows/w1":
			_, _ = w.Write([]byte(`{"id":"w1","name":"Scraper"}`))
		case "/v4/workflows/w1/data":
			if r.URL.Query().Get("format") != "json" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"rows":[{"title":"Hat"}]}`))
		case "/v4/workflows/w1/data/export":
			_, _ = w.Write([]byte(`{"url":"https://example.test/export.csv"}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kadoa.list_workflows", Credentials: kadoaTestCredentials, Input: map[string]any{"limit": 2},
	})
	if err != nil || len(out.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("list_workflows = %#v, %v", out, err)
	}
	for _, action := range []string{"kadoa.get_workflow", "kadoa.get_workflow_data", "kadoa.export_workflow_data"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: kadoaTestCredentials, Input: map[string]any{"workflowId": "w1"},
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
}

func TestKadoaValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newKadoaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kadoa.get_workflow", Credentials: kadoaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kadoa.get_workflow", Credentials: kadoaTestCredentials, Input: map[string]any{"workflowId": "a/b"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "kadoa.list_workflows", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kadoa.list_workflows", Credentials: kadoaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kadoa.unknown", Credentials: kadoaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
