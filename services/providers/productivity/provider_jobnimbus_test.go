package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jobnimbusTestCredentials = `{"apiKey":"secret"}`

func newJobnimbusTestExecutor(t *testing.T, handler http.HandlerFunc) *JobnimbusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JobnimbusExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJobnimbusActions(t *testing.T) {
	t.Parallel()

	executor := newJobnimbusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/contacts":
			if r.URL.Query().Get("size") != "10" || r.URL.Query().Get("sort_direction") != "asc" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"count":1,"results":[{"jnid":"c1"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/contacts/c1":
			_, _ = w.Write([]byte(`{"jnid":"c1","first_name":"Ada"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/contacts":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["first_name"] != "Ada" {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"jnid":"c2","first_name":"Ada"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/contacts/c1":
			_, _ = w.Write([]byte(`{"jnid":"c1","first_name":"Lin"}`))
		case r.URL.Path == "/jobs" || r.URL.Path == "/jobs/j1":
			_, _ = w.Write([]byte(`{"count":1,"results":[{"jnid":"j1"}]}`))
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jobnimbus.list_contacts", Credentials: jobnimbusTestCredentials,
		Input: map[string]any{"size": 10, "sortDirection": "asc"},
	})
	if err != nil || out.(map[string]any)["count"] != 1 {
		t.Fatalf("list_contacts = %#v, %v", out, err)
	}
	for _, action := range []string{"jobnimbus.get_contact", "jobnimbus.create_contact", "jobnimbus.update_contact"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: jobnimbusTestCredentials,
			Input: map[string]any{"contactId": "c1", "data": map[string]any{"first_name": "Ada"}},
		})
		if err != nil || out.(map[string]any)["contact"] == nil {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
	for _, action := range []string{"jobnimbus.list_jobs", "jobnimbus.get_job", "jobnimbus.create_job", "jobnimbus.update_job"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: jobnimbusTestCredentials,
			Input: map[string]any{"jobId": "j1", "data": map[string]any{"name": "Roof"}},
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
}

func TestJobnimbusValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJobnimbusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid secret"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jobnimbus.get_contact", Credentials: jobnimbusTestCredentials},
		{ActionID: "jobnimbus.create_job", Credentials: jobnimbusTestCredentials},
		{ActionID: "jobnimbus.list_contacts", Credentials: jobnimbusTestCredentials, Input: map[string]any{"size": 0}},
		{ActionID: "jobnimbus.list_jobs", Credentials: jobnimbusTestCredentials, Input: map[string]any{"sortDirection": "sideways"}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jobnimbus.list_jobs", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jobnimbus.list_jobs", Credentials: jobnimbusTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jobnimbus.unknown", Credentials: jobnimbusTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
