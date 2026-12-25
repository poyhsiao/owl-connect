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

const betterProposalsTestCredentials = `{"apiKey":"bp-key"}`

func betterProposalsTestExecutor(server *httptest.Server) *betterProposalsExecutor {
	return &betterProposalsExecutor{client: server.Client(), baseURL: server.URL}
}

func betterProposalsExecute(executor *betterProposalsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBetterProposalsActions(t *testing.T) {
	t.Parallel()
	var path, token string
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, token = r.URL.RequestURI(), r.Header.Get("Bptoken")
		_, _ = io.WriteString(w, response)
	})
	executor := betterProposalsTestExecutor(server)

	response = `{"status":"ok","message":"listed","data":[{"id":1},{"id":2},"skip"]}`
	out, err := betterProposalsExecute(executor, "better_proposals.list_proposals", map[string]any{
		"page": float64(2), "per_page": float64(10), "document_type_id": "dt-1",
	}, betterProposalsTestCredentials)
	if err != nil {
		t.Fatalf("list proposals: %v", err)
	}
	if path != "/proposal?document_type_id=dt-1&page=2&per_page=10" || token != "bp-key" {
		t.Fatalf("path = %s token = %s", path, token)
	}
	list := out.(map[string]any)
	if list["status"] != "ok" || list["message"] != "listed" || len(list["items"].([]any)) != 2 {
		t.Fatalf("out = %#v", list)
	}

	response = `{"status":"ok","data":{"id":"abc","name":"proposal"}}`
	out, err = betterProposalsExecute(executor, "better_proposals.get_proposal", map[string]any{"id": "abc"}, betterProposalsTestCredentials)
	if err != nil {
		t.Fatalf("get proposal: %v", err)
	}
	if path != "/proposal/abc" {
		t.Fatalf("path = %s", path)
	}
	if resource := out.(map[string]any)["resource"].(map[string]any); resource["name"] != "proposal" {
		t.Fatalf("out = %#v", out)
	}

	response = `{"status":"ok","data":null}`
	out, err = betterProposalsExecute(executor, "better_proposals.get_settings", map[string]any{}, betterProposalsTestCredentials)
	if err != nil || out.(map[string]any)["resource"] != nil {
		t.Fatalf("settings = %#v err = %v", out, err)
	}

	response = `{"status":"ok","data":{"count":3}}`
	out, err = betterProposalsExecute(executor, "better_proposals.get_proposal_count", map[string]any{}, betterProposalsTestCredentials)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if path != "/proposal/count" || out.(map[string]any)["count"] != float64(3) {
		t.Fatalf("path = %s out = %#v", path, out)
	}
}

func TestBetterProposalsIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/settings" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})
	executor := betterProposalsTestExecutor(server)
	identity, err := executor.QueryIdentity(context.Background(), betterProposalsTestCredentials)
	if err != nil || identity != "better-proposals-api-key" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad key"}`)
	})
	executor = betterProposalsTestExecutor(server)
	_, err = executor.QueryIdentity(context.Background(), betterProposalsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBetterProposalsInvalidInput(t *testing.T) {
	t.Parallel()
	executor := betterProposalsTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"better_proposals.get_proposal", map[string]any{}},
		{"better_proposals.get_template", map[string]any{}},
		{"better_proposals.list_templates", map[string]any{"page": float64(0)}},
		{"better_proposals.list_quotes", map[string]any{"per_page": float64(0)}},
	} {
		_, err := betterProposalsExecute(executor, test.action, test.input, betterProposalsTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := betterProposalsExecute(executor, "better_proposals.unknown", map[string]any{}, betterProposalsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBetterProposalsUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"message":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := betterProposalsTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusUnprocessableEntity, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := betterProposalsExecute(executor, "better_proposals.list_templates", map[string]any{}, betterProposalsTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `not json`
	_, err := betterProposalsExecute(executor, "better_proposals.list_templates", map[string]any{}, betterProposalsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBetterProposalsRedactsSecret(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"Invalid Bptoken: bp-key"}`)
	})
	executor := betterProposalsTestExecutor(server)

	_, err := betterProposalsExecute(executor, "better_proposals.list_templates", map[string]any{}, betterProposalsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "bp-key") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("execute error leaked secret: %v", err)
	}

	_, err = executor.QueryIdentity(context.Background(), betterProposalsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	if strings.Contains(err.Error(), "bp-key") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("identity error leaked secret: %v", err)
	}
}

func TestBetterProposalsCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := betterProposalsTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := betterProposalsExecute(executor, "better_proposals.list_templates", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
