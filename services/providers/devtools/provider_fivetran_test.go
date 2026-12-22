package devtools

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestFivetranActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath, lastQuery, lastAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("authorization")
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		switch r.URL.Path {
		case "/v1/transformation-projects":
			_, _ = io.WriteString(w, `{"data":{"items":[{"id":"p1"}],"next_cursor":"c1"}}`)
		case "/v1/transformation-projects/p1":
			_, _ = io.WriteString(w, `{"data":{"id":"p1","name":"project"}}`)
		case "/v1/external-logging":
			_, _ = io.WriteString(w, `{"data":{"items":[],"next_cursor":null}}`)
		case "/v1/external-logging/l1":
			_, _ = io.WriteString(w, `{"data":{"id":"l1"}}`)
		case "/v1/hybrid-deployment-agents":
			_, _ = io.WriteString(w, `{"data":{"items":[{"id":"a1"}],"next_cursor":null}}`)
		case "/v1/hybrid-deployment-agents/a1":
			_, _ = io.WriteString(w, `{"data":{"id":"a1"}}`)
		case "/v1/account/info":
			_, _ = io.WriteString(w, `{"data":{"account_id":"acc","account_name":"Acme"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &fivetranExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"key","apiSecret":"secret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "fivetran.list_transformation_projects",
		Input:       map[string]any{"limit": float64(1), "cursor": "c0"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if lastPath != "/v1/transformation-projects" || lastQuery != "cursor=c0&limit=1" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	if lastAuth != "Basic a2V5OnNlY3JldA==" {
		t.Fatalf("authorization = %q", lastAuth)
	}
	if out.(map[string]any)["nextCursor"] != "c1" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fivetran.get_transformation_project", Input: map[string]any{"projectId": "p1"}, Credentials: credentials}); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fivetran.list_hybrid_deployment_agents", Input: map[string]any{"groupId": "g1"}, Credentials: credentials}); err != nil {
		t.Fatalf("list agents: %v", err)
	}
	if lastQuery != "groupId=g1" {
		t.Fatalf("query = %q", lastQuery)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fivetran.get_log_service", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fivetran.list_log_services", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestFivetranIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"data":{"account_id":"acc","account_name":"Acme"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	executor := &fivetranExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"apiKey":"key","apiSecret":"secret"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "acc" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusOK
	response = `{"data":{}}`
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
