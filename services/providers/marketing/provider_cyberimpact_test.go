package marketing

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cyberimpactTestExecutor(t *testing.T, handler http.HandlerFunc) *cyberimpactExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCyberimpactExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cyberimpactExecute(executor *cyberimpactExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCyberimpactExecutorListAndGet(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization string
	executor := cyberimpactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		authorization = r.Header.Get("Authorization")
		if r.Method == http.MethodGet && len(strings.Split(strings.Trim(r.URL.Path, "/"), "/")) > 1 {
			_, _ = io.WriteString(w, `{"id":1,"email":"a@b.co"}`)
			return
		}
		field := "members"
		if strings.Contains(r.URL.Path, "groups") {
			field = "groups"
		} else if strings.Contains(r.URL.Path, "templates") {
			field = "templates"
		}
		_, _ = fmt.Fprintf(w, `{"%s":[{"id":1}],"totalCount":1,"page":1,"limit":10,"sort":"date_asc"}`, field)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := cyberimpactExecute(executor, "cyberimpact.list_members", map[string]any{
		"page": float64(1), "limit": float64(10), "status": "active",
	}, credentials)
	if err != nil {
		t.Fatalf("list_members: %v", err)
	}
	if len(out.(map[string]any)["members"].([]any)) != 1 || out.(map[string]any)["totalCount"] != float64(1) {
		t.Fatalf("output = %#v", out)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.get_member", map[string]any{
		"key": "a@b.co", "dateReturnFormat": "ISO8601",
	}, credentials); err != nil {
		t.Fatalf("get_member: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.list_groups", nil, credentials); err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.get_group", map[string]any{"id": float64(1)}, credentials); err != nil {
		t.Fatalf("get_group: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.list_templates", nil, credentials); err != nil {
		t.Fatalf("list_templates: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.get_template", map[string]any{"id": float64(1)}, credentials); err != nil {
		t.Fatalf("get_template: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if len(requests) != 6 {
		t.Fatalf("requests = %v", requests)
	}
}

func TestCyberimpactExecutorMutations(t *testing.T) {
	t.Parallel()
	var requests []string
	var body string
	executor := cyberimpactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		_, _ = io.WriteString(w, `{"id":1}`)
	})
	credentials := `{"apiKey":"secret"}`

	if _, err := cyberimpactExecute(executor, "cyberimpact.create_member", map[string]any{
		"email": "a@b.co", "groupIds": []any{float64(1), float64(2)},
	}, credentials); err != nil {
		t.Fatalf("create_member: %v", err)
	}
	if body != `{"email":"a@b.co","groups":"1,2"}` {
		t.Fatalf("create_member body = %s", body)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.update_member", map[string]any{
		"key": "a@b.co", "firstname": "Ada",
	}, credentials); err != nil {
		t.Fatalf("update_member: %v", err)
	}
	if body != `{"firstname":"Ada"}` {
		t.Fatalf("update_member body = %s", body)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.delete_member", map[string]any{"key": "a@b.co"}, credentials); err != nil {
		t.Fatalf("delete_member: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.create_group", map[string]any{"title": "News", "isPublic": true}, credentials); err != nil {
		t.Fatalf("create_group: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.update_group", map[string]any{"id": float64(1), "title": "News2"}, credentials); err != nil {
		t.Fatalf("update_group: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.delete_group", map[string]any{"id": float64(1)}, credentials); err != nil {
		t.Fatalf("delete_group: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.create_template", map[string]any{"title": "T", "bodyHtml": "<p>hi</p>"}, credentials); err != nil {
		t.Fatalf("create_template: %v", err)
	}
	if _, err := cyberimpactExecute(executor, "cyberimpact.replace_template", map[string]any{"id": float64(1), "title": "T2", "bodyText": "hi"}, credentials); err != nil {
		t.Fatalf("replace_template: %v", err)
	}
	out, err := cyberimpactExecute(executor, "cyberimpact.delete_template", map[string]any{"id": float64(1)}, credentials)
	if err != nil {
		t.Fatalf("delete_template: %v", err)
	}
	if out.(map[string]any)["result"].(map[string]any)["id"] != float64(1) {
		t.Fatalf("output = %#v", out)
	}
	want := "POST /members,PATCH /members/a%40b.co,DELETE /members/a%40b.co," +
		"POST /groups,PATCH /groups/1,DELETE /groups/1," +
		"POST /templates,PUT /templates/1,DELETE /templates/1"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCyberimpactExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cyberimpactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"cyberimpact.create_member", map[string]any{}},
		{"cyberimpact.update_member", map[string]any{"key": "a@b.co"}},
		{"cyberimpact.update_group", map[string]any{"id": float64(1)}},
		{"cyberimpact.create_template", map[string]any{"bodyHtml": "<p>hi</p>"}},
		{"cyberimpact.replace_template", map[string]any{"id": float64(1)}},
		{"cyberimpact.get_member", map[string]any{"key": ".."}},
		{"cyberimpact.unknown", nil},
	} {
		_, err := cyberimpactExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "cyberimpact.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCyberimpactExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cyberimpactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := cyberimpactExecute(executor, "cyberimpact.list_members", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCyberimpactExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"invalid"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := cyberimpactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := cyberimpactExecute(executor, "cyberimpact.list_members", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
