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

func TestKommoExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, auth string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/api/v4/account":
			_, _ = io.WriteString(w, `{"id":123,"name":"Acme","subdomain":"acme"}`)
		case r.URL.Path == "/api/v4/leads/pipelines" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"_embedded":{"pipelines":[{"id":1,"name":"Default"}]},"_page":1}`)
		case strings.HasPrefix(r.URL.Path, "/api/v4/leads/pipelines/"):
			_, _ = io.WriteString(w, `{"id":1,"name":"Default"}`)
		case r.URL.Path == "/api/v4/leads" || r.URL.Path == "/api/v4/contacts" ||
			r.URL.Path == "/api/v4/companies" || r.URL.Path == "/api/v4/tasks" ||
			r.URL.Path == "/api/v4/users":
			collection := strings.TrimPrefix(r.URL.Path, "/api/v4/")
			_, _ = io.WriteString(w, `{"_embedded":{"`+collection+`":[{"id":1,"name":"One"}]},"_page":1,"_page_count":1,"_total_items":1}`)
		default:
			_, _ = io.WriteString(w, `{"id":1,"name":"One"}`)
		}
	})
	executor := NewKommoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"kommo-secret","subdomain":"acme"}`

	for _, tc := range []struct {
		action, path, query, key string
		input                    map[string]any
	}{
		{"kommo.get_account", "/api/v4/account", "with=custom_fields", "account", map[string]any{"with": "custom_fields"}},
		{"kommo.list_leads", "/api/v4/leads", "limit=10&order%5Bupdated_at%5D=desc", "leads", map[string]any{"limit": float64(10), "orderUpdatedAt": "desc"}},
		{"kommo.get_lead", "/api/v4/leads/42", "", "lead", map[string]any{"id": float64(42)}},
		{"kommo.list_contacts", "/api/v4/contacts", "", "contacts", nil},
		{"kommo.get_contact", "/api/v4/contacts/7", "", "contact", map[string]any{"id": float64(7)}},
		{"kommo.list_companies", "/api/v4/companies", "", "companies", nil},
		{"kommo.get_company", "/api/v4/companies/8", "", "company", map[string]any{"id": float64(8)}},
		{"kommo.list_tasks", "/api/v4/tasks", "filter%5Bis_completed%5D=0", "tasks", map[string]any{"isCompleted": false}},
		{"kommo.get_task", "/api/v4/tasks/9", "", "task", map[string]any{"id": float64(9)}},
		{"kommo.list_users", "/api/v4/users", "", "users", nil},
		{"kommo.get_user", "/api/v4/users/5", "", "user", map[string]any{"id": float64(5)}},
		{"kommo.list_pipelines", "/api/v4/leads/pipelines", "", "pipelines", nil},
		{"kommo.get_pipeline", "/api/v4/leads/pipelines/3", "", "pipeline", map[string]any{"id": float64(3)}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != http.MethodGet || last.path != tc.path || last.query != tc.query || last.auth != "Bearer kommo-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"kommo.get_lead", nil},
		{"kommo.get_lead", map[string]any{"id": float64(0)}},
		{"kommo.list_leads", map[string]any{"statusPipelineId": float64(1)}},
		{"kommo.list_tasks", map[string]any{"entityIds": []any{float64(1)}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, cred := range []string{`{}`, `{"apiKey":"kommo-secret"}`, `{"apiKey":"kommo-secret","subdomain":"evil.example.com"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "kommo.get_account", Credentials: cred,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kommo.get_account"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kommo.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"bad kommo-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kommo.get_account", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "kommo-secret") {
		t.Fatalf("error leaked secret: %v", err)
	}

	if got, err := kommoBaseURL("https://acme.kommo.com", ""); err != nil || got != "https://acme.kommo.com" {
		t.Fatalf("kommoBaseURL = %q, %v", got, err)
	}
}
