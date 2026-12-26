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

const manatalCredentials = `{"apiKey":"matal-secret"}`

func newManatalTestExecutor(t *testing.T, handler http.HandlerFunc) *manatalExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewManatalExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestManatalActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newManatalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"results":[{"id":1}],"count":1,"next":null,"previous":null}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"manatal.list_candidates", map[string]any{"fullName": "Ada", "pageSize": 10}},
		{"manatal.get_candidate", map[string]any{"candidateId": 1}},
		{"manatal.create_candidate", map[string]any{"fullName": "Ada", "email": "a@b.com"}},
		{"manatal.update_candidate", map[string]any{"candidateId": 1, "fullName": "Grace"}},
		{"manatal.list_jobs", map[string]any{"positionName": "Engineer"}},
		{"manatal.get_job", map[string]any{"jobId": 2}},
		{"manatal.create_job", map[string]any{"positionName": "Engineer"}},
		{"manatal.update_job", map[string]any{"jobId": 2, "isPublished": true}},
		{"manatal.list_organizations", map[string]any{"name": "Acme"}},
		{"manatal.get_organization", map[string]any{"organizationId": 3}},
		{"manatal.create_organization", map[string]any{"name": "Acme"}},
		{"manatal.update_organization", map[string]any{"organizationId": 3, "name": "Acme2"}},
		{"manatal.list_matches", map[string]any{"stageIn": "screening"}},
		{"manatal.get_match", map[string]any{"matchId": 4}},
		{"manatal.create_match", map[string]any{"job": 2, "candidate": 1}},
		{"manatal.update_match", map[string]any{"matchId": 4, "isActive": false}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: manatalCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if authorization != "Token matal-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if !strings.Contains(calls[0], "full_name=Ada") || !strings.Contains(calls[0], "page_size=10") {
		t.Fatalf("list_candidates call = %q", calls[0])
	}
	if bodies["POST /candidates/"]["full_name"] != "Ada" || bodies["PATCH /candidates/1/"]["full_name"] != "Grace" {
		t.Fatalf("candidate bodies = %#v", bodies)
	}
	if bodies["POST /matches/"]["candidate"] != float64(1) {
		t.Fatalf("match body = %#v", bodies["POST /matches/"])
	}
}

func TestManatalValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newManatalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "manatal.get_candidate"},
		{ActionID: "manatal.update_job", Input: map[string]any{"jobId": "abc"}},
		{ActionID: "manatal.get_match"},
	} {
		request.Credentials = manatalCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "manatal.unknown", Credentials: manatalCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "manatal.list_candidates"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestManatalUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"detail":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"detail":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"detail":"Token matal-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newManatalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "manatal.list_candidates", Credentials: manatalCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "matal-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
