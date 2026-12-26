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

const eventeeTestCredentials = `{"apiKey":"secret-eventee-token"}`

func newEventeeTestExecutor(t *testing.T, handler http.HandlerFunc) *eventeeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEventeeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEventeeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		path   string
		resp   string
		key    string
	}{
		{"eventee.get_event_content", "/content", `{"halls":[],"lectures":[],"workshops":[],"pauses":[],"speakers":[],"tracks":[]}`, "content"},
		{"eventee.list_reviews", "/reviews", `[{"id":"r1"}]`, "reviews"},
		{"eventee.list_groups", "/groups", `[{"id":"g1"}]`, "groups"},
		{"eventee.list_participants", "/participants", `[{"id":"p1"}]`, "participants"},
		{"eventee.list_registrations", "/registrations", `[{"id":"reg1"}]`, "registrations"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotAuth string
			executor := newEventeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
				_, _ = io.WriteString(w, tc.resp)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: eventeeTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotAuth != "Bearer secret-eventee-token" {
				t.Errorf("request = %s auth=%q", gotPath, gotAuth)
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestEventeeValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEventeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventee.unknown", Credentials: eventeeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventee.list_groups", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	bad := newEventeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-eventee-token"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventee.list_groups", Credentials: eventeeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-eventee-token") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
