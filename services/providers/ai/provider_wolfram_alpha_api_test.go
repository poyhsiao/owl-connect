package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wolframAlphaAPITestCredentials = `{"apiKey":"wolfram-secret"}`

func newWolframAlphaAPITestExecutor(t *testing.T, handler http.HandlerFunc) *wolframAlphaAPIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWolframAlphaApiExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL + "/api"
	executor.recognizerURL = server.URL + "/recognizer/query.jsp"
	return executor
}

func TestWolframAlphaAPIActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAppID, gotQuery, gotUnits, gotTimeout string
	executor := newWolframAlphaAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAppID, gotQuery = r.URL.Path, r.URL.Query().Get("appid"), r.URL.Query().Get("i")
		gotUnits, gotTimeout = r.URL.Query().Get("units"), r.URL.Query().Get("timeout")
		if gotPath == "/recognizer/query.jsp" {
			_, _ = w.Write([]byte(`{"timing":42,"query":[{"accepted":"true","domain":"Math","resultsignificancescore":0.9,"spellingCorrection":"integrate x^2","summarybox":{"path":"input"}}]}`))
			return
		}
		if gotPath == "/api/v1/spoken" {
			_, _ = w.Write([]byte("the integral of x squared"))
			return
		}
		_, _ = w.Write([]byte("x^3/3 + constant"))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wolfram_alpha_api.get_short_answer", Credentials: wolframAlphaAPITestCredentials,
		Input: map[string]any{"query": "integrate x^2", "units": "metric", "timeout": float64(10)},
	})
	if err != nil {
		t.Fatalf("get_short_answer: %v", err)
	}
	if gotPath != "/api/v1/result" || gotAppID != "wolfram-secret" || gotQuery != "integrate x^2" ||
		gotUnits != "metric" || gotTimeout != "10" {
		t.Fatalf("path=%s appid=%s query=%s units=%s timeout=%s", gotPath, gotAppID, gotQuery, gotUnits, gotTimeout)
	}
	if out.(map[string]any)["answer"] != "x^3/3 + constant" {
		t.Fatalf("out=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wolfram_alpha_api.get_spoken_result", Credentials: wolframAlphaAPITestCredentials,
		Input: map[string]any{"query": "integrate x^2"},
	})
	if err != nil {
		t.Fatalf("get_spoken_result: %v", err)
	}
	if out.(map[string]any)["result"] != "the integral of x squared" {
		t.Fatalf("out=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wolfram_alpha_api.validate_query", Credentials: wolframAlphaAPITestCredentials,
		Input: map[string]any{"query": "integrate x^2", "mode": "voice"},
	})
	if err != nil {
		t.Fatalf("validate_query: %v", err)
	}
	validated := out.(map[string]any)
	if validated["accepted"] != true || validated["domain"] != "Math" || validated["timingMs"] != float64(42) ||
		validated["summaryBoxPath"] != "input" || validated["mode"] != "voice" {
		t.Fatalf("validated=%#v", validated)
	}
}

func TestWolframAlphaAPIValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWolframAlphaAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("invalid appid wolfram-secret"))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wolfram_alpha_api.get_short_answer", Input: map[string]any{}, Credentials: wolframAlphaAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wolfram_alpha_api.get_short_answer", Input: map[string]any{"query": "2+2", "timeout": float64(0)},
		Credentials: wolframAlphaAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wolfram_alpha_api.get_short_answer", Input: map[string]any{"query": "2+2"},
		Credentials: wolframAlphaAPITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wolfram-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wolfram_alpha_api.get_short_answer", Input: map[string]any{"query": "2+2"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wolfram_alpha_api.unknown", Credentials: wolframAlphaAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
