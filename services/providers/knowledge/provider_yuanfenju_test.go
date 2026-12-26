package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const yuanfenjuTestCredentials = `{"apiKey":"test-secret"}`

func newYuanfenjuTestExecutor(t *testing.T, handler http.HandlerFunc) *YuanfenjuExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewYuanfenjuExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestYuanfenjuActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "yuanfenju.analyze_bazi_compatibility", input: map[string]any{"firstPerson": map[string]any{"x": "y"}, "secondPerson": map[string]any{"x": "y"}}},
		{action: "yuanfenju.convert_calendar", input: map[string]any{"direction": "solar_to_lunar", "year": 1, "month": 1, "day": 1}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newYuanfenjuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("api_key") != "test-secret" {
					t.Errorf("missing auth query")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: yuanfenjuTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestYuanfenjuValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newYuanfenjuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yuanfenju.analyze_bazi_compatibility", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yuanfenju.analyze_bazi_compatibility", Credentials: yuanfenjuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yuanfenju" + ".unknown", Credentials: yuanfenjuTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newYuanfenjuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yuanfenju.analyze_bazi_compatibility", Credentials: yuanfenjuTestCredentials, Input: map[string]any{"firstPerson": map[string]any{"x": "y"}, "secondPerson": map[string]any{"x": "y"}}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newYuanfenjuTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "yuanfenju.analyze_bazi_compatibility", Credentials: yuanfenjuTestCredentials, Input: map[string]any{"firstPerson": map[string]any{"x": "y"}, "secondPerson": map[string]any{"x": "y"}}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
