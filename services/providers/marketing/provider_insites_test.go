package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const insitesCredentials = `{"apiKey":"insites-secret"}`

func newInsitesTestExecutor(t *testing.T, handler http.HandlerFunc) *insitesExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewInsitesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestInsitesActions(t *testing.T) {
	t.Parallel()
	var gotKey, gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	executor := newInsitesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotMethod, gotPath, gotQuery = r.Header.Get("api-key"), r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		switch gotPath {
		case "/report":
			_, _ = io.WriteString(w, `{"status":"ok","reportId":"r1"}`)
		case "/report/r1":
			_, _ = io.WriteString(w, `{"status":"ok","report_status":"complete","report":{"id":"r1"}}`)
		case "/llm/report-fetch/r1":
			_, _ = io.WriteString(w, `{"status":"ok","report_status":"complete","report":{"llm":true}}`)
		case "/reports":
			_, _ = io.WriteString(w, `{"status":"ok","reports":[{"id":"r1"}]}`)
		default:
			t.Errorf("unexpected %s %s", gotMethod, gotPath)
		}
	})

	started, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "insites.start_audit",
		Input:       map[string]any{"url": "https://example.com", "priority": "normal", "pagesToAnalyze": float64(5)},
		Credentials: insitesCredentials,
	})
	if err != nil || gotKey != "insites-secret" || gotMethod != http.MethodPost || started.(map[string]any)["reportId"] != "r1" {
		t.Fatalf("start_audit = %#v, %s key=%q, %v", started, gotMethod, gotKey, err)
	}
	if gotBody["pages_to_analyse"] != float64(5) || gotBody["url"] != "https://example.com" {
		t.Fatalf("start_audit body = %#v", gotBody)
	}
	audit, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "insites.get_audit", Input: map[string]any{"reportId": "r1", "includeDatasets": true},
		Credentials: insitesCredentials,
	})
	if err != nil || gotQuery != "include_datasets=true" || audit.(map[string]any)["reportStatus"] != "complete" {
		t.Fatalf("get_audit = %#v, query=%q, %v", audit, gotQuery, err)
	}
	llm, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "insites.get_llm_audit", Input: map[string]any{"reportId": "r1"},
		Credentials: insitesCredentials,
	})
	if err != nil || gotPath != "/llm/report-fetch/r1" || llm.(map[string]any)["report"].(map[string]any)["llm"] != true {
		t.Fatalf("get_llm_audit = %#v, %v", llm, err)
	}
	audits, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "insites.list_audits", Input: map[string]any{"orderBy": "overall_score", "orderDirection": "desc", "limit": float64(10)},
		Credentials: insitesCredentials,
	})
	if err != nil || len(audits.(map[string]any)["reports"].([]any)) != 1 || !strings.Contains(gotQuery, "order=") {
		t.Fatalf("list_audits = %#v, query=%q, %v", audits, gotQuery, err)
	}
}

func TestInsitesInputValidation(t *testing.T) {
	t.Parallel()
	executor := newInsitesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing url", "insites.start_audit", map[string]any{}},
		{"bad priority", "insites.start_audit", map[string]any{"url": "https://example.com", "priority": "urgent"}},
		{"missing reportId", "insites.get_audit", map[string]any{}},
		{"missing llm reportId", "insites.get_llm_audit", map[string]any{}},
		{"bad orderBy", "insites.list_audits", map[string]any{"orderBy": "unknown"}},
		{"listId too short", "insites.list_audits", map[string]any{"listId": "abc"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: insitesCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestInsitesCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := newInsitesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "insites.list_audits", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow insites-secret"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad insites-secret"}`, "provider_error", 502},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newInsitesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "insites.list_audits", Input: map[string]any{}, Credentials: insitesCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "insites-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestInsitesUnknownAction(t *testing.T) {
	t.Parallel()
	_, err := NewInsitesExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "insites.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
