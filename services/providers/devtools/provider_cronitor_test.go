package devtools

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cronitorTestExecutor(t *testing.T, handler http.HandlerFunc) *cronitorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCronitorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cronitorExecute(executor *cronitorExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCronitorExecutorListAndGetMonitor(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization, version string
	executor := cronitorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		authorization, version = r.Header.Get("Authorization"), r.Header.Get("Cronitor-Version")
		if r.URL.Path == "/monitors" {
			_, _ = io.WriteString(w, `{"monitors":[{"key":"m1","type":"job"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"key":"m1","type":"job","name":"Nightly"}`)
	})

	credentials := `{"apiKey":"secret"}`
	out, err := cronitorExecute(executor, "cronitor.list_monitors", nil, credentials)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if monitors := out.(map[string]any)["monitors"].([]any); len(monitors) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if _, err := cronitorExecute(executor, "cronitor.get_monitor", map[string]any{"key": "m1"}, credentials); err != nil {
		t.Fatalf("get: %v", err)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:"))
	if authorization != wantAuth || version != "2025-11-28" {
		t.Fatalf("auth=%q version=%q", authorization, version)
	}
	if strings.Join(requests, ",") != "GET /monitors,GET /monitors/m1" {
		t.Fatalf("requests = %v", requests)
	}
}

func TestCronitorExecutorMutations(t *testing.T) {
	t.Parallel()
	var calls []string
	var body string
	executor := cronitorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		calls = append(calls, r.Method+" "+r.URL.Path)
		_, _ = io.WriteString(w, `{"key":"m1","type":"check"}`)
	})
	credentials := `{"apiKey":"secret"}`

	if _, err := cronitorExecute(executor, "cronitor.create_monitor", map[string]any{
		"type": "check", "key": "m1", "name": "Ping", "grace_seconds": float64(60),
	}, credentials); err != nil {
		t.Fatalf("create: %v", err)
	}
	if body != `{"grace_seconds":60,"key":"m1","name":"Ping","type":"check"}` {
		t.Fatalf("create body = %s", body)
	}
	if _, err := cronitorExecute(executor, "cronitor.update_monitor", map[string]any{
		"key": "m1", "note": "updated",
	}, credentials); err != nil {
		t.Fatalf("update: %v", err)
	}
	if body != `{"note":"updated"}` {
		t.Fatalf("update body = %s", body)
	}
	out, err := cronitorExecute(executor, "cronitor.delete_monitor", map[string]any{"key": "m1"}, credentials)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if strings.Join(calls, ",") != "POST /monitors,POST /monitors/m1,DELETE /monitors/m1" {
		t.Fatalf("calls = %v", calls)
	}
	if out.(map[string]any)["deleted"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestCronitorExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cronitorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"cronitor.get_monitor", map[string]any{}},
		{"cronitor.create_monitor", map[string]any{"type": "job"}},
		{"cronitor.create_monitor", map[string]any{"type": "unknown", "key": "m1"}},
		{"cronitor.update_monitor", map[string]any{"key": "m1"}},
		{"cronitor.delete_monitor", map[string]any{"key": ".."}},
		{"cronitor.unknown", nil},
	} {
		_, err := cronitorExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "cronitor.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCronitorExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cronitorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := cronitorExecute(executor, "cronitor.list_monitors", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCronitorExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"detail":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error":{"message":"bad secret"}}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := cronitorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := cronitorExecute(executor, "cronitor.get_monitor", map[string]any{"key": "m1"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
