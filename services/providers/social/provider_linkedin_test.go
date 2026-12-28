package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const linkedinTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newLinkedinTestExecutor(t *testing.T, handler http.HandlerFunc) *LinkedinExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLinkedinExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLinkedinActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "linkedin.get_current_member", input: map[string]any{"postUrn": "urn:li:share:1"}},
		{action: "linkedin.create_article_post", input: map[string]any{"authorUrn": "sample", "commentary": "sample", "postUrn": "urn:li:share:1", "sourceUrl": "sample"}},
		{action: "linkedin.create_reshare", input: map[string]any{"authorUrn": "sample", "parentPostUrn": "sample", "postUrn": "urn:li:share:1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newLinkedinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: linkedinTestCredentials, Input: tc.input,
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

func TestLinkedinValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newLinkedinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linkedin.get_current_member", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linkedin.create_article_post", Credentials: linkedinTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linkedin" + ".unknown", Credentials: linkedinTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newLinkedinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linkedin.get_current_member", Credentials: linkedinTestCredentials, Input: map[string]any{"postUrn": "urn:li:share:1"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newLinkedinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linkedin.get_current_member", Credentials: linkedinTestCredentials, Input: map[string]any{"postUrn": "urn:li:share:1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
