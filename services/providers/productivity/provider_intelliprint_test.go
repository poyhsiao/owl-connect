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

func TestIntelliprintExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var auth string
	executor := NewIntelliprintExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path+"?"+r.URL.RawQuery)
		auth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"data":[{"id":"x1"}],"total_available":1,"has_more":false}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"intelliprint.list_prints", map[string]any{"limit": float64(5), "fields": []any{"id"}}},
		{"intelliprint.get_print", map[string]any{"id": "p1"}},
		{"intelliprint.list_backgrounds", map[string]any{"team": "t1"}},
		{"intelliprint.get_background", map[string]any{"id": "b1"}},
		{"intelliprint.list_mailing_lists", map[string]any{}},
		{"intelliprint.get_mailing_list", map[string]any{"id": "m1"}},
		{"intelliprint.list_mailing_list_recipients", map[string]any{"mailingListId": "m1"}},
		{"intelliprint.get_mailing_list_recipient", map[string]any{"mailingListId": "m1", "id": "r1"}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if auth != "secret" || len(calls) != 8 || !strings.Contains(calls[0], "limit=5") {
		t.Fatalf("calls=%#v auth=%q", calls, auth)
	}
}

func TestIntelliprintExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIntelliprintExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "intelliprint.list_prints", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"intelliprint.get_print", map[string]any{}},
		{"intelliprint.list_mailing_list_recipients", map[string]any{}},
		{"intelliprint.get_mailing_list_recipient", map[string]any{"mailingListId": "m1"}},
		{"intelliprint.unknown", map[string]any{}},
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

func TestIntelliprintExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIntelliprintExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad secret"}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "intelliprint.list_prints", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
