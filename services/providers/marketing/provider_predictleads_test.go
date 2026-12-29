package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const predictleadsTestCredentials = `{"apiKey":"predict-key","apiToken":"predict-secret"}`

func newPredictleadsTestExecutor(t *testing.T, handler http.HandlerFunc) *predictleadsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPredictleadsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPredictleadsActions(t *testing.T) {
	t.Parallel()
	cases := []struct{ action, path string }{
		{"predictleads.lookup_company", "/companies/example.com"},
		{"predictleads.list_job_openings", "/companies/example.com/job_openings"},
		{"predictleads.list_news_events", "/companies/example.com/news_events"},
		{"predictleads.list_technology_detections", "/companies/example.com/technology_detections"},
		{"predictleads.list_financing_events", "/companies/example.com/financing_events"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, key, token, query string
			executor := newPredictleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				path, key, token, query = r.URL.Path, r.Header.Get("X-Api-Key"), r.Header.Get("X-Api-Token"), r.URL.RawQuery
				_, _ = io.WriteString(w, `{"data":[]}`)
			})
			input := map[string]any{"domain": "example.com"}
			if tc.action != "predictleads.lookup_company" {
				input["page"] = float64(2)
				input["limit"] = float64(10)
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: input, Credentials: predictleadsTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || key != "predict-key" || token != "predict-secret" || out == nil {
				t.Fatalf("path=%q key=%q token=%q out=%#v", path, key, token, out)
			}
			if tc.action != "predictleads.lookup_company" && query != "limit=10&page=2" {
				t.Fatalf("query = %q", query)
			}
		})
	}
}

func TestPredictleadsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPredictleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"errors":[{"detail":"predict-secret rejected"}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "predictleads.lookup_company", Credentials: predictleadsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "predictleads.unknown", Credentials: predictleadsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":"predict-key"}`, `{"apiKey":"predict-key","apiToken":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "predictleads.lookup_company", Input: map[string]any{"domain": "example.com"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "predictleads.lookup_company", Input: map[string]any{"domain": "example.com"}, Credentials: predictleadsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "predict-secret") || strings.Contains(err.Error(), "predict-key") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPredictleadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "predictleads.lookup_company", Input: map[string]any{"domain": "example.com"}, Credentials: predictleadsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
