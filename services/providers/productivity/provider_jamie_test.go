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

func TestJamieExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var apiKey string
	executor := NewJamieExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		apiKey = r.Header.Get("x-api-key")
		_, _ = io.WriteString(w, `{"result":{"data":{"json":{"meetings":[],"tasks":[],"results":[],"tags":[]}}}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	var creds map[string]any
	_ = json.Unmarshal([]byte(`{"apiKey":"secret","keyScope":"personal"}`), &creds)
	credentials, _ := json.Marshal(creds)
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"jamie.list_meetings", map[string]any{"limit": float64(5)}},
		{"jamie.get_meeting", map[string]any{"meetingId": "m1"}},
		{"jamie.list_tasks", map[string]any{}},
		{"jamie.search_meetings", map[string]any{"query": "budget"}},
		{"jamie.list_tags", map[string]any{}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: string(credentials),
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if apiKey != "secret" || len(calls) != 5 || !strings.Contains(calls[0], "/v1/me/meetings.list") {
		t.Fatalf("calls = %#v, key = %q", calls, apiKey)
	}
}

func TestJamieExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewJamieExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"secret","keyScope":"invalid"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jamie.list_tags", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	creds := `{"apiKey":"secret","keyScope":"personal"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"jamie.get_meeting", map[string]any{}},
		{"jamie.search_meetings", map[string]any{}},
		{"jamie.list_meetings", map[string]any{"userEmail": "a@b.com"}},
		{"jamie.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestJamieExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewJamieExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad key secret"}`)
	}).Client()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jamie.list_tags", Credentials: `{"apiKey":"secret","keyScope":"personal"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
