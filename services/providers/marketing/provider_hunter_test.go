package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const hunterCredentials = `{"apiKey":"hunter-secret"}`

func newHunterTestExecutor(t *testing.T, handler http.HandlerFunc) *hunterExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHunterExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHunterReadActions(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotPath, gotQuery string
	executor := newHunterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath, gotQuery = r.Header.Get("x-api-key"), r.URL.Path, r.URL.RawQuery
		_, _ = io.WriteString(w, `{"data":{"ok":true}}`)
	})

	for _, test := range []struct {
		action string
		path   string
		input  map[string]any
		query  string
	}{
		{"hunter.account_information", "/account", map[string]any{}, ""},
		{"hunter.company_enrichment", "/companies/find", map[string]any{"domain": "example.com"}, "domain=example.com"},
		{"hunter.domain_search", "/domain-search", map[string]any{"domain": "example.com", "limit": float64(3)}, "domain=example.com&limit=3"},
		{"hunter.email_count", "/email-count", map[string]any{"company": "Acme"}, "company=Acme"},
		{"hunter.email_finder", "/email-finder", map[string]any{"domain": "example.com", "full_name": "Ada Lovelace"}, "domain=example.com&full_name=Ada+Lovelace"},
		{"hunter.email_verifier", "/email-verifier", map[string]any{"email": "a@example.com"}, "email=a%40example.com"},
		{"hunter.combined_enrichment", "/combined/find", map[string]any{"email": "a@example.com"}, "email=a%40example.com"},
		{"hunter.people_enrichment", "/people/find", map[string]any{"linkedin_handle": "ada"}, "linkedin_handle=ada"},
		{"hunter.get_lead", "/leads/42", map[string]any{"id": float64(42)}, ""},
		{"hunter.list_custom_attributes", "/leads_custom_attributes", map[string]any{}, ""},
		{"hunter.list_leads_lists", "/leads_lists", map[string]any{"limit": float64(5)}, "limit=5"},
	} {
		t.Run(test.action, func(t *testing.T) {
			gotPath, gotQuery = "", ""
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: hunterCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if gotKey != "hunter-secret" || gotPath != test.path || gotQuery != test.query {
				t.Fatalf("%s request = %s?%s key=%q", test.action, gotPath, gotQuery, gotKey)
			}
			if out.(map[string]any)["data"].(map[string]any)["ok"] != true {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestHunterWriteActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotBody map[string]any
	bodies := map[string]map[string]any{}
	executor := newHunterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		} else {
			gotBody = nil
		}
		bodies[gotMethod+" "+gotPath] = gotBody
		_, _ = io.WriteString(w, `{"data":{"id":42}}`)
	})

	for _, test := range []struct {
		action string
		method string
		path   string
		input  map[string]any
		key    string
	}{
		{"hunter.create_lead", http.MethodPost, "/leads", map[string]any{"email": "a@example.com"}, "email"},
		{"hunter.upsert_lead", http.MethodPut, "/leads", map[string]any{"email": "a@example.com"}, "email"},
		{"hunter.create_leads_list", http.MethodPost, "/leads_lists", map[string]any{"name": "VIP"}, "name"},
		{"hunter.discover_companies", http.MethodPost, "/discover", map[string]any{"query": "AI startups"}, "query"},
		{"hunter.update_lead", http.MethodPut, "/leads/42", map[string]any{"id": float64(42), "position": "CEO"}, "position"},
	} {
		t.Run(test.action, func(t *testing.T) {
			gotBody = nil
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: hunterCredentials,
			})
			if err != nil || gotMethod != test.method || gotPath != test.path || gotBody[test.key] == nil {
				t.Fatalf("%s = %s %s %#v, err=%v", test.action, gotMethod, gotPath, gotBody, err)
			}
		})
	}

	deleted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hunter.delete_lead", Input: map[string]any{"id": float64(42)}, Credentials: hunterCredentials,
	})
	if err != nil || gotMethod != http.MethodDelete || deleted.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_lead = %#v, %s, %v", deleted, gotMethod, err)
	}
	updateBody := bodies[http.MethodPut+" /leads/42"]
	if _, hasID := updateBody["id"]; hasID {
		t.Fatalf("update_lead should omit id from body: %#v", updateBody)
	}
}

func TestHunterListLeadsQuery(t *testing.T) {
	t.Parallel()

	var gotQuery string
	executor := newHunterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hunter.list_leads",
		Input: map[string]any{
			"sending_status":    []any{"draft", "sent"},
			"custom_attributes": map[string]any{"tier": "gold"},
			"limit":             float64(10),
		},
		Credentials: hunterCredentials,
	})
	if err != nil {
		t.Fatalf("list_leads: %v", err)
	}
	if !strings.Contains(gotQuery, "sending_status%5B%5D=draft") || !strings.Contains(gotQuery, "custom_attributes%5Btier%5D=gold") {
		t.Fatalf("query = %q", gotQuery)
	}
}

func TestHunterInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHunterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing email for create_lead", "hunter.create_lead", map[string]any{}},
		{"no domain or company", "hunter.domain_search", map[string]any{}},
		{"no email or linkedin", "hunter.combined_enrichment", map[string]any{}},
		{"email_finder missing name", "hunter.email_finder", map[string]any{"domain": "example.com"}},
		{"email_finder missing target", "hunter.email_finder", map[string]any{"full_name": "Ada"}},
		{"discover without query or filters", "hunter.discover_companies", map[string]any{}},
		{"update_lead without fields", "hunter.update_lead", map[string]any{"id": float64(1)}},
		{"invalid lead id", "hunter.get_lead", map[string]any{"id": "abc"}},
		{"limit too high", "hunter.domain_search", map[string]any{"domain": "example.com", "limit": float64(101)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: hunterCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHunterCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHunterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hunter.account_information", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"errors":[{"details":"slow hunter-secret"}]}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad hunter-secret"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"errors":[{"details":"invalid domain"}]}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHunterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "hunter.account_information", Input: map[string]any{}, Credentials: hunterCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "hunter-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHunterUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHunterExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "hunter.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
