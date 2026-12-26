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

func formspreeTestExecutor(t *testing.T, handler http.HandlerFunc) *formspreeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFormspreeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func formspreeExecute(executor *formspreeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFormspreeListSubmissions(t *testing.T) {
	t.Parallel()
	var path, authorization string
	var query map[string][]string
	executor := formspreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, `{"fields":["email"],"submissions":[{"email":"a@b.co","_status":"approved","_date":"2026-01-01"}],"count":1,"limit":10,"offset":0}`)
	})

	out, err := formspreeExecute(executor, "formspree.list_submissions", map[string]any{
		"form_id": "xabc123",
		"limit":   float64(10),
		"spam":    false,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/forms/xabc123/submissions" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if query["limit"][0] != "10" || query["spam"][0] != "false" {
		t.Fatalf("query = %#v", query)
	}
	submissions := out.(map[string]any)["submissions"].([]any)
	first := submissions[0].(map[string]any)
	if first["email"] != "a@b.co" || first["status"] != "approved" || first["submitted_at"] != "2026-01-01" {
		t.Fatalf("submission = %#v", first)
	}
	if out.(map[string]any)["page"].(map[string]any)["count"] != 1 {
		t.Fatalf("page = %#v", out.(map[string]any)["page"])
	}
}

func TestFormspreeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := formspreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	_, err := formspreeExecute(executor, "formspree.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = formspreeExecute(executor, "formspree.list_submissions", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = formspreeExecute(executor, "formspree.list_submissions", map[string]any{"form_id": "x"}, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := formspreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := formspreeExecute(executor, "formspree.list_submissions", map[string]any{"form_id": "x"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
