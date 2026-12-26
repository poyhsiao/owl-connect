package productivity

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bidsketchTestCredentials = `{"apiKey":"bs-token"}`

func bidsketchTestExecutor(server *httptest.Server) *bidsketchExecutor {
	return &bidsketchExecutor{client: server.Client(), baseURL: server.URL}
}

func bidsketchExecute(executor *bidsketchExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBidsketchActions(t *testing.T) {
	t.Parallel()
	var path, authorization string
	response := `[]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.RequestURI(), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, response)
	})
	executor := bidsketchTestExecutor(server)

	response = `[{"id":1,"name":"ACME"},{"id":2,"name":"Globex"}]`
	out, err := bidsketchExecute(executor, "bidsketch.list_clients", map[string]any{"page": float64(2), "perPage": float64(50)}, bidsketchTestCredentials)
	if err != nil {
		t.Fatalf("list clients: %v", err)
	}
	if path != "/clients.json?page=2&per_page=50" || authorization != `Token token="bs-token"` {
		t.Fatalf("path = %s authorization = %s", path, authorization)
	}
	if clients := out.(map[string]any)["clients"].([]any); len(clients) != 2 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"id":7,"name":"ACME"}`
	out, err = bidsketchExecute(executor, "bidsketch.get_client", map[string]any{"clientId": float64(7)}, bidsketchTestCredentials)
	if err != nil {
		t.Fatalf("get client: %v", err)
	}
	if path != "/clients/7.json" {
		t.Fatalf("path = %s", path)
	}
	if client := out.(map[string]any)["client"].(map[string]any); client["id"] != float64(7) {
		t.Fatalf("out = %#v", out)
	}

	response = `{"id":9,"name":"Proposal","content":{"fees":[]}}`
	_, err = bidsketchExecute(executor, "bidsketch.get_proposal_content", map[string]any{"proposalId": float64(9)}, bidsketchTestCredentials)
	if err != nil {
		t.Fatalf("get proposal content: %v", err)
	}
	if path != "/proposals/9/content.json" {
		t.Fatalf("path = %s", path)
	}
}

func TestBidsketchIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"total":3}`)
	})
	executor := bidsketchTestExecutor(server)
	identity, err := executor.QueryIdentity(context.Background(), bidsketchTestCredentials)
	if err != nil || identity != "bidsketch-api-token" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"bad token"}`)
	})
	executor = bidsketchTestExecutor(server)
	_, err = executor.QueryIdentity(context.Background(), bidsketchTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBidsketchInvalidInput(t *testing.T) {
	t.Parallel()
	executor := bidsketchTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"bidsketch.get_client", map[string]any{}},
		{"bidsketch.get_proposal", map[string]any{"proposalId": float64(0)}},
		{"bidsketch.list_client_proposals", map[string]any{}},
		{"bidsketch.list_clients", map[string]any{"page": float64(0)}},
		{"bidsketch.list_proposals", map[string]any{"perPage": float64(101)}},
	} {
		_, err := bidsketchExecute(executor, test.action, test.input, bidsketchTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := bidsketchExecute(executor, "bidsketch.unknown", map[string]any{}, bidsketchTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBidsketchUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"message":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := bidsketchTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := bidsketchExecute(executor, "bidsketch.list_clients", map[string]any{}, bidsketchTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `[{"id":1}, "bad"]`
	_, err := bidsketchExecute(executor, "bidsketch.list_clients", map[string]any{}, bidsketchTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	response = `not json`
	_, err = bidsketchExecute(executor, "bidsketch.list_clients", map[string]any{}, bidsketchTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBidsketchRedactsSecret(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"Unauthorized Token token=\"bs-token\""}`)
	})
	executor := bidsketchTestExecutor(server)

	_, err := bidsketchExecute(executor, "bidsketch.list_clients", map[string]any{}, bidsketchTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "bs-token") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("execute error leaked secret: %v", err)
	}

	_, err = executor.QueryIdentity(context.Background(), bidsketchTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	if strings.Contains(err.Error(), "bs-token") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("identity error leaked secret: %v", err)
	}
}

func TestBidsketchCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := bidsketchTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := bidsketchExecute(executor, "bidsketch.list_clients", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
