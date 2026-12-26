package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHexProjectsAndRuns(t *testing.T) {
	t.Parallel()
	const secret = "hxtp-secret"
	var seen url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen = r.URL.Query()
		switch {
		case r.Method == "GET" && r.URL.Path == "/projects":
			_, _ = w.Write([]byte(`{"values":[{"id":"p1"}],"pagination":{"next":null}}`))
		case r.Method == "GET" && r.URL.Path == "/projects/p1":
			_, _ = w.Write([]byte(`{"id":"p1","name":"Demo"}`))
		case r.Method == "POST" && r.URL.Path == "/projects/p1/runs":
			_, _ = w.Write([]byte(`{"runId":"r1","projectId":"p1","runUrl":"https://hex.tech/r1"}`))
		case r.Method == "GET" && r.URL.Path == "/projects/p1/runs":
			_, _ = w.Write([]byte(`{"runs":[{"runId":"r1"}],"nextPage":null}`))
		case r.Method == "GET" && r.URL.Path == "/projects/p1/runs/r1":
			_, _ = w.Write([]byte(`{"runId":"r1","projectId":"p1","status":"COMPLETED"}`))
		case r.Method == "DELETE" && r.URL.Path == "/projects/p1/runs/r1":
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewHexExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hex.list_projects", Credentials: creds,
		Input: map[string]any{"limit": 10, "statuses": []any{"ACTIVE", "ARCHIVED"}},
	})
	if err != nil {
		t.Fatalf("list_projects: %v", err)
	}
	if seen.Get("statuses") != "ACTIVE,ARCHIVED" || seen.Get("limit") != "10" {
		t.Fatalf("query = %v", seen)
	}
	if _, ok := out.(map[string]any)["values"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"hex.get_project", map[string]any{"projectId": "p1"}},
		{"hex.run_project", map[string]any{"projectId": "p1", "dryRun": true}},
		{"hex.list_project_runs", map[string]any{"projectId": "p1"}},
		{"hex.get_run_status", map[string]any{"projectId": "p1", "runId": "r1", "enableExpandedStats": true}},
		{"hex.cancel_run", map[string]any{"projectId": "p1", "runId": "r1"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"hex.get_project", map[string]any{}},
		{"hex.get_run_status", map[string]any{"projectId": "p1"}},
		{"hex.run_project", map[string]any{"projectId": "p1", "dryRun": "yes"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hex.list_projects"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hex.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHexUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hxtp-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"Bearer ` + secret + ` rejected"}`))
	})
	executor := NewHexExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hex.list_projects", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rate limit"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hex.list_projects", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
