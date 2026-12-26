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

func livespaceTestExecutor(t *testing.T, handler http.HandlerFunc) *livespaceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLivespaceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/public/json/"

	return executor
}

func TestLivespaceExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := livespaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		switch r.URL.Path {
		case "/api/public/json/_Api/auth_call/_api_method/getToken":
			if r.Form.Get("_api_auth") != "key" || r.Form.Get("_api_key") != "secret" {
				t.Errorf("token form = %#v", r.Form)
			}
			_, _ = io.WriteString(w, `{"status":true,"data":{"token":"tok","session_id":"sess"}}`)
		default:
			calls = append(calls, r.Method+" "+r.URL.Path)
			data := r.Form.Get("data")
			if !strings.Contains(data, `"_api_sha":"`) || !strings.Contains(data, `"_api_session":"sess"`) || !strings.Contains(data, `"_api_key":"secret"`) {
				t.Errorf("signed data = %q", data)
			}
			_, _ = io.WriteString(w, `{"status":true,"result":200,"data":{"id":1}}`)
		}
	})
	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"livespace.get_current_user", nil, "Default/User_getInfo"},
		{"livespace.list_users", nil, "Default/User_getAll"},
		{"livespace.get_person", map[string]any{"id": 1}, "Contact/get"},
		{"livespace.list_people", map[string]any{"limit": 10}, "Contact/getAllSimple"},
		{"livespace.search_people", map[string]any{"query": "Ann"}, "Search/getResult"},
		{"livespace.create_person", map[string]any{"contact": map[string]any{"name": "Ann"}}, "Contact/addContact"},
		{"livespace.update_person", map[string]any{"id": 1, "contact": map[string]any{"name": "Ann"}}, "Contact/editContact"},
		{"livespace.delete_person", map[string]any{"id": 1}, "Contact/deleteContact"},
		{"livespace.get_company", map[string]any{"id": 1}, "Contact/get"},
		{"livespace.list_companies", map[string]any{"offset": 5}, "Contact/getAllSimple"},
		{"livespace.search_companies", map[string]any{"query": "Acme"}, "Search/getResult"},
		{"livespace.create_company", map[string]any{"company": map[string]any{"name": "Acme"}}, "Contact/addCompany"},
		{"livespace.update_company", map[string]any{"id": 1, "company": map[string]any{"name": "Acme"}}, "Contact/editCompany"},
		{"livespace.delete_company", map[string]any{"id": 1}, "Contact/deleteCompany"},
		{"livespace.get_deal", map[string]any{"id": 2}, "Deal/get"},
		{"livespace.list_deals", map[string]any{"filters": map[string]any{"state": "open"}}, "Deal/getAll"},
		{"livespace.search_deals", map[string]any{"query": "Big"}, "Search/getResult"},
		{"livespace.create_deal", map[string]any{"deal": map[string]any{"name": "Big"}}, "Deal/addDeal"},
		{"livespace.update_deal", map[string]any{"id": 2, "deal": map[string]any{"name": "Big"}}, "Deal/editDeal"},
		{"livespace.delete_deal", map[string]any{"id": 2}, "Deal/deleteDeal"},
		{"livespace.get_task", map[string]any{"id": 3}, "Todo/get"},
		{"livespace.list_tasks", map[string]any{"filters": map[string]any{}}, "Todo/getTodoObjects"},
		{"livespace.get_tasks_for_object", map[string]any{"type": "deal", "id": 2}, "Todo/getForObject"},
		{"livespace.create_task", map[string]any{"todo": map[string]any{"title": "Call"}}, "Todo/addTodo"},
		{"livespace.update_task", map[string]any{"id": 3, "todo": map[string]any{"title": "Call"}}, "Todo/editTodo"},
		{"livespace.delete_task", map[string]any{"id": 3}, "Todo/removeTodo"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input,
			Credentials: `{"apiKey":"secret","apiSecret":"s3cr3t","subdomain":"acme"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		object := out.(map[string]any)
		if object["status"] != true {
			t.Fatalf("%s output = %#v", test.action, object)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	if calls[0] != "POST /api/public/json/Default/User_getInfo" || calls[9] != "POST /api/public/json/Contact/getAllSimple" {
		t.Fatalf("unexpected calls: %v", calls[:10])
	}
}

func TestLivespaceExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := livespaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{
		"", "bad", `{}`, `{"apiKey":"secret"}`,
		`{"apiKey":"secret","apiSecret":"s3cr3t"}`,
		`{"apiKey":"secret","apiSecret":"s3cr3t","subdomain":"https://evil.example/path"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "livespace.get_current_user", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"livespace.get_person", nil, "invalid_input"},
		{"livespace.create_company", nil, "invalid_input"},
		{"livespace.update_company", map[string]any{"id": 1}, "invalid_input"},
		{"livespace.search_people", nil, "invalid_input"},
		{"livespace.get_tasks_for_object", map[string]any{"type": "deal"}, "invalid_input"},
		{"livespace.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input,
			Credentials: `{"apiKey":"secret","apiSecret":"s3cr3t","subdomain":"acme"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = livespaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":false,"result":530,"error":{"message":"bad key secret"}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "livespace.get_current_user",
		Credentials: `{"apiKey":"secret","apiSecret":"s3cr3t","subdomain":"acme"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusUnauthorized)
	for _, secret := range []string{"secret", "s3cr3t"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("credential leaked in error: %v", err)
		}
	}
}
