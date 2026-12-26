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

func flyTestExecutor(t *testing.T, handler http.HandlerFunc) *flyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &flyExecutor{client: server.Client(), baseURL: server.URL + "/v1"}
}

func flyExecute(e *flyExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fly-secret"}`,
	})
}

func TestFlyExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, auth string
	var body map[string]any
	e := flyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, auth = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		_, _ = w.Write([]byte(`{"ok":true,"apps":[{"name":"app1"}]}`))
	})

	out, err := flyExecute(e, "fly.list_apps", map[string]any{"org_slug": "personal"})
	if err != nil || method != http.MethodGet || path != "/v1/apps" || query != "org_slug=personal" || auth != "Bearer fly-secret" {
		t.Fatalf("list_apps: %v %s %s %s", err, method, path, query)
	}
	if out.(map[string]any)["apps"] == nil {
		t.Fatalf("out = %#v", out)
	}

	_, err = flyExecute(e, "fly.get_app", map[string]any{"app_name": "app1"})
	if err != nil || path != "/v1/apps/app1" {
		t.Fatalf("get_app: %v %s", err, path)
	}

	_, err = flyExecute(e, "fly.list_machines", map[string]any{"app_name": "app1", "summary": true})
	if err != nil || path != "/v1/apps/app1/machines" || query != "summary=true" {
		t.Fatalf("list_machines: %v %s %s", err, path, query)
	}

	_, err = flyExecute(e, "fly.create_machine", map[string]any{"app_name": "app1", "config": map[string]any{"image": "alpine"}, "region": "iad"})
	if err != nil || method != http.MethodPost || path != "/v1/apps/app1/machines" || body["config"].(map[string]any)["image"] != "alpine" || body["region"] != "iad" {
		t.Fatalf("create_machine: %v %s %s %#v", err, method, path, body)
	}

	_, err = flyExecute(e, "fly.get_machine", map[string]any{"app_name": "app1", "machine_id": "m/1"})
	if err != nil || path != "/v1/apps/app1/machines/m%2F1" {
		t.Fatalf("get_machine: %v %s", err, path)
	}

	for _, action := range []string{"fly.start_machine", "fly.stop_machine", "fly.restart_machine"} {
		out, err = flyExecute(e, action, map[string]any{"app_name": "app1", "machine_id": "m1", "signal": "SIGTERM"})
		if err != nil || method != http.MethodPost || out.(map[string]any)["ok"] != true {
			t.Fatalf("%s: %v %s %#v", action, err, method, out)
		}
	}

	_, err = flyExecute(e, "fly.wait_for_machine", map[string]any{"app_name": "app1", "machine_id": "m1", "state": "started", "timeout": 10})
	if err != nil || path != "/v1/apps/app1/machines/m1/wait" || query != "state=started&timeout=10" {
		t.Fatalf("wait_for_machine: %v %s %s", err, path, query)
	}
}

func TestFlyExecutorValidation(t *testing.T) {
	t.Parallel()
	e := flyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := flyExecute(e, "fly.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"fly.list_apps", map[string]any{}},
		{"fly.get_app", map[string]any{}},
		{"fly.create_machine", map[string]any{"app_name": "a", "config": "bad"}},
		{"fly.start_machine", map[string]any{"app_name": "a"}},
		{"fly.stop_machine", map[string]any{"app_name": "a", "machine_id": "m", "signal": "BAD"}},
		{"fly.wait_for_machine", map[string]any{"app_name": "a", "machine_id": "m", "state": "bad"}},
	} {
		_, err = flyExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFlyExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := flyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid fly-secret"}`))
	})
	_, err := flyExecute(e, "fly.list_apps", map[string]any{"org_slug": "personal"})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fly-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := flyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = flyExecute(e429, "fly.list_apps", map[string]any{"org_slug": "personal"})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
}

func TestFlyExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := flyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "fly.list_apps", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
