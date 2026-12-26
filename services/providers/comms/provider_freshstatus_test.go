package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func freshstatusTestExecutor(t *testing.T, handler http.HandlerFunc) *freshstatusExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFreshstatusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func freshstatusExecute(executor *freshstatusExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFreshstatusListServices(t *testing.T) {
	t.Parallel()
	var path, authorization string
	executor := freshstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"count":1,"next":null,"previous":null,"results":[{"id":1,"name":"API"}]}`)
	})

	out, err := freshstatusExecute(executor, "freshstatus.list_services", nil, `{"apiKey":"secret","subdomain":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/services/" || authorization != providers.RESTBasicAuth("secret", ":acme") {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if out.(map[string]any)["count"] != 1 || out.(map[string]any)["services"].([]any)[0].(map[string]any)["name"] != "API" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshstatusCreateAndDeleteService(t *testing.T) {
	t.Parallel()
	var method, path string
	var body []byte
	executor := freshstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		if method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, `{"id":3,"name":"API"}`)
	})

	out, err := freshstatusExecute(executor, "freshstatus.create_service", map[string]any{
		"name": "API", "groupId": float64(2),
		"displayOptions": map[string]any{"uptimeHistoryEnabled": "true"},
	}, `{"apiKey":"secret","subdomain":"acme"}`)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if method != http.MethodPost || path != "/services/" {
		t.Fatalf("create request = %s %s", method, path)
	}
	if !strings.Contains(string(body), `"group":2`) || !strings.Contains(string(body), `"uptime_history_enabled":"true"`) {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["service"].(map[string]any)["id"] != float64(3) {
		t.Fatalf("create output = %#v", out)
	}
	out, err = freshstatusExecute(executor, "freshstatus.delete_service", map[string]any{"serviceId": float64(3)}, `{"apiKey":"secret","subdomain":"acme"}`)
	if err != nil || method != http.MethodDelete || path != "/services/3/" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete: method=%s path=%s out=%#v err=%v", method, path, out, err)
	}
}

func TestFreshstatusGroups(t *testing.T) {
	t.Parallel()
	var path string
	executor := freshstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if strings.HasSuffix(path, "/groups/") && r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"count":0,"results":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":4,"name":"Core"}`)
	})

	out, err := freshstatusExecute(executor, "freshstatus.list_groups", nil, `{"apiKey":"secret","subdomain":"acme"}`)
	if err != nil || path != "/groups/" || out.(map[string]any)["groups"].([]any) == nil {
		t.Fatalf("list_groups: path=%s out=%#v err=%v", path, out, err)
	}
	out, err = freshstatusExecute(executor, "freshstatus.create_group", map[string]any{"name": "Core"}, `{"apiKey":"secret","subdomain":"acme"}`)
	if err != nil || out.(map[string]any)["group"].(map[string]any)["name"] != "Core" {
		t.Fatalf("create_group: out=%#v err=%v", out, err)
	}
}

func TestFreshstatusValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := freshstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"freshstatus.get_service", nil},
		{"freshstatus.update_service", map[string]any{"serviceId": float64(1)}},
		{"freshstatus.update_group", map[string]any{"groupId": float64(1)}},
		{"freshstatus.delete_group", nil},
	} {
		_, err := freshstatusExecute(executor, test.action, test.input, `{"apiKey":"secret","subdomain":"acme"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := freshstatusExecute(executor, "freshstatus.unknown", nil, `{"apiKey":"secret","subdomain":"acme"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, credentials := range []string{`{}`, `{"apiKey":"secret"}`, `{"apiKey":"secret","subdomain":"bad.sub"}`} {
		_, err := freshstatusExecute(executor, "freshstatus.list_services", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"detail":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"detail":"bad acme secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"detail":"invalid service"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := freshstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := freshstatusExecute(executor, "freshstatus.get_service", map[string]any{"serviceId": float64(1)}, `{"apiKey":"secret","subdomain":"acme"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && (strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "acme")) {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
