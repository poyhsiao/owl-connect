package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const benchmarkoneTestCredentials = `{"apiKey":"secret"}`

func newBenchmarkoneTestExecutor(t *testing.T, handler http.HandlerFunc) *benchmarkoneExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBenchmarkoneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBenchmarkoneActions(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newBenchmarkoneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("api_key"); got != "secret" {
			t.Errorf("api_key = %q", got)
		}
		switch r.URL.Path {
		case "/contact/search":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_, _ = io.WriteString(w, `[{"contactId":"c1"}]`)
		case "/contact":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			if r.Method == http.MethodPut {
				_, _ = io.WriteString(w, `{"contactId":"c1","firstName":"Ada"}`)
				return
			}
			_, _ = io.WriteString(w, `{"contactId":"c2"}`)
		case "/settings/contactStatus":
			_, _ = io.WriteString(w, `[{"id":"1","name":"Active"}]`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	contacts, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "benchmarkone.search_contacts", Credentials: benchmarkoneTestCredentials,
		Input: map[string]any{
			"contactId": " c1 ", "firstName": " Ada ",
			"emailAddresses": []any{"ada@example.com", " ", "grace@example.com"},
		},
	})
	if err != nil {
		t.Fatalf("search_contacts: %v", err)
	}
	if gotBody["contactId"] != "c1" || gotBody["firstName"] != "Ada" {
		t.Fatalf("search body = %#v", gotBody)
	}
	emails := gotBody["emails"].([]any)
	if len(emails) != 2 || emails[0].(map[string]any)["address"] != "ada@example.com" {
		t.Fatalf("search emails = %#v", emails)
	}
	if items := contacts.(map[string]any)["contacts"].([]any); len(items) != 1 {
		t.Fatalf("contacts = %#v", contacts)
	}

	created, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "benchmarkone.create_contact", Credentials: benchmarkoneTestCredentials,
		Input: map[string]any{"contact": map[string]any{"firstName": "Ada"}},
	})
	if err != nil || created.(map[string]any)["contact"].(map[string]any)["contactId"] != "c2" {
		t.Fatalf("create_contact = %#v, %v", created, err)
	}

	updated, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "benchmarkone.update_contact", Credentials: benchmarkoneTestCredentials,
		Input: map[string]any{"contactId": "c1", "contact": map[string]any{"firstName": "Ada"}},
	})
	if err != nil {
		t.Fatalf("update_contact: %v", err)
	}
	if gotBody["contactId"] != "c1" || gotBody["firstName"] != "Ada" {
		t.Fatalf("update body = %#v", gotBody)
	}
	if updated.(map[string]any)["contact"].(map[string]any)["firstName"] != "Ada" {
		t.Fatalf("updated = %#v", updated)
	}

	statuses, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "benchmarkone.list_contact_statuses", Credentials: benchmarkoneTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_contact_statuses: %v", err)
	}
	if values := statuses.(map[string]any)["values"].([]any); len(values) != 1 {
		t.Fatalf("values = %#v", statuses)
	}
}

func TestBenchmarkoneInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBenchmarkoneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"search without fields", "benchmarkone.search_contacts", nil},
		{"search blank fields", "benchmarkone.search_contacts", map[string]any{"firstName": "  ", "emailAddresses": []any{" "}}},
		{"create without contact", "benchmarkone.create_contact", nil},
		{"update without contactId", "benchmarkone.update_contact", map[string]any{"contact": map[string]any{"firstName": "Ada"}}},
		{"update without contact", "benchmarkone.update_contact", map[string]any{"contactId": "c1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: benchmarkoneTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBenchmarkoneUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"Message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"message":"bad request"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newBenchmarkoneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "benchmarkone.list_contact_statuses", Credentials: benchmarkoneTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestBenchmarkoneInvalidPayload(t *testing.T) {
	t.Parallel()

	executor := newBenchmarkoneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[1,2]`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "benchmarkone.list_contact_sources", Credentials: benchmarkoneTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBenchmarkoneCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBenchmarkoneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "benchmarkone.list_contact_statuses", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
