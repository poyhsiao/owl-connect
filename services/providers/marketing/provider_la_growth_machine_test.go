package marketing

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

func TestLaGrowthMachineExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, auth, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(raw)}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/members":
			_, _ = io.WriteString(w, `[{"id":"m1","label":"Acme"}]`)
		case r.URL.Path == "/audiences" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"audiences":[{"id":"a1","name":"Prospects"}]}`)
		case r.URL.Path == "/audiences/create" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":"a2","name":"Created"}}`)
		case r.URL.Path == "/audiences/a1/detail":
			_, _ = io.WriteString(w, `{"data":{"id":"a1","name":"Prospects"}}`)
		case r.URL.Path == "/audiences/a1/leads":
			_, _ = io.WriteString(w, `{"data":[{"leadId":"l1"}],"total":1}`)
		case r.URL.Path == "/leads/search":
			_, _ = io.WriteString(w, `{"data":[{"leadId":"l1"}],"tooManyResults":false}`)
		case r.URL.Path == "/leads" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"leadId":"l2"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})
	executor := NewLaGrowthMachineExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"lgm-secret"}`

	for _, tc := range []struct {
		action, method, path, query, key string
		input                            map[string]any
	}{
		{"la_growth_machine.list_members", http.MethodGet, "/members", "", "members", nil},
		{"la_growth_machine.list_audiences", http.MethodGet, "/audiences", "", "audiences", nil},
		{"la_growth_machine.create_audience", http.MethodPost, "/audiences/create", "", "audience", map[string]any{"name": "Created"}},
		{"la_growth_machine.get_audience_detail", http.MethodGet, "/audiences/a1/detail", "", "audience", map[string]any{"audienceId": "a1"}},
		{"la_growth_machine.get_audience_leads", http.MethodGet, "/audiences/a1/leads", "limit=25&skip=5", "leads", map[string]any{"audienceId": "a1", "skip": float64(5), "limit": float64(25)}},
		{"la_growth_machine.search_leads", http.MethodGet, "/leads/search", "email=a%40example.com", "leads", map[string]any{"email": "a@example.com"}},
		{"la_growth_machine.create_or_update_lead", http.MethodPost, "/leads", "", "lead", map[string]any{"leadId": "l2", "firstname": "Ann"}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.auth != "Bearer lgm-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	var body map[string]any
	_ = json.Unmarshal([]byte(last.body), &body)
	if body["leadId"] != "l2" || body["firstname"] != "Ann" {
		t.Fatalf("create_or_update_lead body = %s", last.body)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"la_growth_machine.create_audience", map[string]any{}},
		{"la_growth_machine.get_audience_detail", nil},
		{"la_growth_machine.get_audience_leads", nil},
		{"la_growth_machine.search_leads", map[string]any{"firstname": ""}},
		{"la_growth_machine.create_or_update_lead", map[string]any{"firstname": "Ann"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "la_growth_machine.list_members"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "la_growth_machine.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid lgm-secret"}}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "la_growth_machine.list_members", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if !strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "lgm-secret") {
		t.Fatalf("error = %v", err)
	}
}
