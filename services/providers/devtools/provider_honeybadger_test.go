package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHoneybadgerActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hb-api-key"
	seen := map[string]string{}
	var eventBody string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/check_in/") {
			if got := r.Header.Get("X-API-Key"); got != secret {
				t.Errorf("x-api-key = %q", got)
			}
		}
		raw, _ := io.ReadAll(r.Body)
		seen[r.Method+" "+r.URL.Path] = string(raw)
		if r.URL.Path == "/v1/events" {
			eventBody = string(raw)
		}
		switch r.URL.Path {
		case "/v1/notices":
			_, _ = w.Write([]byte(`{"id":"notice-1"}`))
		case "/v1/events":
			_, _ = w.Write([]byte(`{"id":"batch-1","errors":false,"events":[{"id":"e1","status":202}]}`))
		case "/v1/deploys":
			_, _ = w.Write([]byte(`{"status":"deployed"}`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	})
	executor := NewHoneybadgerExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "honeybadger.report_exception", Credentials: creds,
		Input: map[string]any{"error": map[string]any{"class": "RuntimeError", "message": "boom"}},
	})
	if err != nil {
		t.Fatalf("report_exception: %v", err)
	}
	if out.(map[string]any)["notice"].(map[string]any)["id"] != "notice-1" {
		t.Fatalf("out = %#v", out)
	}

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"report_event", map[string]any{"events": []any{map[string]any{"name": "e1"}, map[string]any{"name": "e2"}}}},
		{"report_deployment", map[string]any{"deploy": map[string]any{"environment": "prod"}}},
		{"report_check_in", map[string]any{"id": "ci-1"}},
		{"report_check_in", map[string]any{"slug": "nightly"}},
		{"report_check_in_with_payload", map[string]any{"checkInId": "ci-1", "checkIn": map[string]any{"status": "ok", "exitCode": 0}}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "honeybadger." + tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if eventBody != "{\"name\":\"e1\"}\n{\"name\":\"e2\"}" {
		t.Fatalf("eventBody = %q", eventBody)
	}
	if _, ok := seen["GET /v1/check_in/"+secret+"/nightly"]; !ok {
		t.Fatal("check-in by slug did not use apiKey path segment")
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"report_exception", map[string]any{}},
		{"report_deployment", map[string]any{}},
		{"report_check_in", map[string]any{"id": "ci-1", "slug": "nightly"}},
		{"report_check_in_with_payload", map[string]any{"checkInId": "ci-1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "honeybadger." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "honeybadger.report_check_in", Input: map[string]any{"id": "ci-1"}})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "honeybadger.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHoneybadgerErrorMappingAndRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hb-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, secret) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"Invalid ` + secret + `"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	executor := NewHoneybadgerExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "honeybadger.report_check_in", Credentials: `{"apiKey":"` + secret + `"}`,
		Input: map[string]any{"slug": "nightly"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "honeybadger.report_check_in", Credentials: `{"apiKey":"` + secret + `"}`,
		Input: map[string]any{"id": "ci-1"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
