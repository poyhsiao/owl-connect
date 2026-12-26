package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestIssueBadgeExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var lastBody map[string]any
	executor := NewIssueBadgeExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		if r.Body != nil {
			lastBody = nil
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		_, _ = io.WriteString(w, `{"success":true,"data":{"id":"b1"}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"issue_badge.list_badges", map[string]any{}},
		{"issue_badge.issue_badge", map[string]any{"badge_id": "b1", "name": "Alice"}},
		{"issue_badge.list_issued_badges", map[string]any{"page": float64(1)}},
		{"issue_badge.get_issued_badge", map[string]any{"id": "enc-1"}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if len(calls) != 4 || !strings.Contains(calls[2], "page=1") || calls[3] != "GET /issue/get/enc-1?" {
		t.Fatalf("calls = %#v", calls)
	}
	if lastBody != nil {
		t.Fatalf("last body = %#v", lastBody)
	}
}

func TestIssueBadgeExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIssueBadgeExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "issue_badge.list_badges", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"issue_badge.issue_badge", map[string]any{"badge_id": "b1"}},
		{"issue_badge.get_issued_badge", map[string]any{}},
		{"issue_badge.get_issued_badge", map[string]any{"id": ".."}},
		{"issue_badge.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestIssueBadgeExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIssueBadgeExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret"}`)
	}).Client()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "issue_badge.list_badges", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
