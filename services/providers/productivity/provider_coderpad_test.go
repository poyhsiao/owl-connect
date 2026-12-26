package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const coderpadTestCredentials = `{"apiKey":"cp_secret"}`

func newCoderpadTestExecutor(t *testing.T, handler http.HandlerFunc) *CoderpadExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoderpadExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoderpadActions(t *testing.T) {
	t.Parallel()

	var paths []string
	var gotAuth, gotContentType string
	executor := newCoderpadTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI())
		gotAuth = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			gotContentType = r.Header.Get("Content-Type")
		}
		_, _ = io.WriteString(w, `{"status":"OK","data":{"id":"p1"},"organization_name":"Acme"}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		want     string
	}{
		{"coderpad.list_pads", map[string]any{"page": float64(2), "sort": "newest"}, "GET /api/pads/?page=2&sort=newest"},
		{"coderpad.get_pad", map[string]any{"padId": "p1"}, "GET /api/pads/p1"},
		{"coderpad.create_pad", map[string]any{"title": "Interview", "language": "go"}, "POST /api/pads/"},
		{"coderpad.list_pad_events", map[string]any{"padId": "p1"}, "GET /api/pads/p1/events"},
		{"coderpad.list_questions", nil, "GET /api/questions/"},
		{"coderpad.get_question", map[string]any{"questionId": float64(5)}, "GET /api/questions/5"},
		{"coderpad.get_organization", nil, "GET /api/organization"},
		{"coderpad.get_organization_stats", map[string]any{"startTime": "2026-01-01", "endTime": "2026-02-01"}, "GET /api/organization/stats?end_time=2026-02-01&start_time=2026-01-01"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: coderpadTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)["status"] != "OK" {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
	}
	if len(paths) != len(cases) {
		t.Fatalf("paths = %#v", paths)
	}
	for i, tc := range cases {
		if paths[i] != tc.want {
			t.Fatalf("call %d (%s) = %q, want %q", i, tc.actionID, paths[i], tc.want)
		}
	}
	if gotAuth != `Token token="cp_secret"` || !strings.HasPrefix(gotContentType, "multipart/form-data") {
		t.Fatalf("auth = %q, content-type = %q", gotAuth, gotContentType)
	}
}

func TestCoderpadErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCoderpadTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/pads/bad":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"status":"ERROR","message":"bad cp_secret"}`)
		case "/api/pads/":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		default:
			_, _ = io.WriteString(w, `{"status":"OK"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coderpad.get_organization", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coderpad.get_pad", Input: map[string]any{}, Credentials: coderpadTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coderpad.get_organization_stats", Input: map[string]any{"startTime": "2026-01-01"}, Credentials: coderpadTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coderpad.get_pad", Input: map[string]any{"padId": "bad"}, Credentials: coderpadTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cp_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coderpad.list_pads", Credentials: coderpadTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
