package security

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

const hybridAnalysisCredentials = `{"apiKey":"ha-secret-key"}`

func newHybridAnalysisTestExecutor(t *testing.T, handler http.HandlerFunc) *hybridAnalysisExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHybridAnalysisExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHybridAnalysisActions(t *testing.T) {
	t.Parallel()

	var gotKey string
	executor := newHybridAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("api-key")
		switch r.URL.EscapedPath() {
		case "/key/current":
			_, _ = io.WriteString(w, `{"auth_level":100,"auth_level_name":"premium"}`)
		case "/search/hash":
			if r.URL.Query().Get("hash") != "abc" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"sha256s":["abc"],"reports":[{"sha256":"abc"}]}`)
		case "/overview/a%2Fb":
			_, _ = io.WriteString(w, `{"sha256":"a/b","verdict":"clean"}`)
		case "/report/r1/state":
			_, _ = io.WriteString(w, `{"state":"SUCCESS"}`)
		case "/report/r1/summary":
			_, _ = io.WriteString(w, `{"summary":"ok"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.EscapedPath())
		}
	})

	key, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hybrid_analysis.get_current_key", Input: map[string]any{}, Credentials: hybridAnalysisCredentials,
	})
	if err != nil || gotKey != "ha-secret-key" || key.(map[string]any)["authLevelName"] != "premium" {
		t.Fatalf("get_current_key = %#v, key=%q, %v", key, gotKey, err)
	}
	search, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hybrid_analysis.search_hash", Input: map[string]any{"hash": "abc"}, Credentials: hybridAnalysisCredentials,
	})
	if err != nil || len(search.(map[string]any)["sha256s"].([]any)) != 1 {
		t.Fatalf("search_hash = %#v, %v", search, err)
	}
	overview, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hybrid_analysis.get_overview", Input: map[string]any{"sha256": "a/b"}, Credentials: hybridAnalysisCredentials,
	})
	if err != nil || overview.(map[string]any)["overview"].(map[string]any)["verdict"] != "clean" {
		t.Fatalf("get_overview = %#v, %v", overview, err)
	}
	state, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hybrid_analysis.get_report_state", Input: map[string]any{"reportId": "r1"}, Credentials: hybridAnalysisCredentials,
	})
	if err != nil || state.(map[string]any)["state"].(map[string]any)["state"] != "SUCCESS" {
		t.Fatalf("get_report_state = %#v, %v", state, err)
	}
	summary, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hybrid_analysis.get_report_summary", Input: map[string]any{"reportId": "r1"}, Credentials: hybridAnalysisCredentials,
	})
	if err != nil || summary.(map[string]any)["summary"].(map[string]any)["summary"] != "ok" {
		t.Fatalf("get_report_summary = %#v, %v", summary, err)
	}
}

func TestHybridAnalysisInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHybridAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing hash", "hybrid_analysis.search_hash", map[string]any{}},
		{"missing sha256", "hybrid_analysis.get_overview", map[string]any{}},
		{"missing reportId state", "hybrid_analysis.get_report_state", map[string]any{}},
		{"missing reportId summary", "hybrid_analysis.get_report_summary", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: hybridAnalysisCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHybridAnalysisCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHybridAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hybrid_analysis.get_current_key", Input: map[string]any{}, Credentials: credentials,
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
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow ha-secret-key"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad ha-secret-key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHybridAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "hybrid_analysis.get_current_key", Input: map[string]any{}, Credentials: hybridAnalysisCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "ha-secret-key") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHybridAnalysisUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHybridAnalysisExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "hybrid_analysis.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
