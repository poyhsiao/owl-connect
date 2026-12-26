package devtools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const healthchecksIOTestCredentials = `{"apiKey":"hc_secret"}`

func newHealthchecksIOTestExecutor(t *testing.T, handler http.HandlerFunc) *healthchecksIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHealthchecksIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHealthchecksIOActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newHealthchecksIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("x-api-key") != "hc_secret" {
			t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		_, _ = io.WriteString(w, `{"checks":[{"name":"daily"}],"pings":[],"flips":[],"channels":[],"badges":{},"name":"daily"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.list_checks", Credentials: healthchecksIOTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["checks"].([]any)) != 1 {
		t.Fatalf("list_checks = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.create_check", Credentials: healthchecksIOTestCredentials,
		Input: map[string]any{"name": "daily", "schedule": "0 * * * *"},
	})
	if err != nil || out.(map[string]any)["check"].(map[string]any)["name"] != "daily" {
		t.Fatalf("create_check = %#v, %v", out, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.pause_check", Credentials: healthchecksIOTestCredentials,
		Input: map[string]any{"uuid": "ck 1"},
	})
	if err != nil {
		t.Fatalf("pause_check: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.list_flips", Credentials: healthchecksIOTestCredentials,
		Input: map[string]any{"check_id": "ck 1", "seconds": 3600},
	})
	if err != nil {
		t.Fatalf("list_flips: %v", err)
	}
	if len(seen) != 4 || seen[0] != "GET /checks/" || seen[1] != "POST /checks/" ||
		seen[2] != "POST /checks/ck%201/pause" || seen[3] != "GET /checks/ck%201/flips/?seconds=3600" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHealthchecksIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHealthchecksIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"bad hc_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.create_check", Credentials: healthchecksIOTestCredentials,
		Input: map[string]any{"name": "daily"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.update_check", Credentials: healthchecksIOTestCredentials,
		Input: map[string]any{"uuid": "ck_1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "healthchecks_io.list_checks", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.list_checks", Credentials: healthchecksIOTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hc_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "healthchecks_io.unknown", Credentials: healthchecksIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
