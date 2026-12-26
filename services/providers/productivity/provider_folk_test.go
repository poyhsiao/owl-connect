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

func folkTestExecutor(t *testing.T, handler http.HandlerFunc) *folkExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &folkExecutor{client: server.Client(), baseURL: server.URL}
}

func folkExecute(e *folkExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"folk-secret"}`,
	})
}

func TestFolkExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, auth string
	var body map[string]any
	e := folkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, auth = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization")
		if method == http.MethodPost || method == http.MethodPatch {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case path == "/v1/users/me":
			_, _ = w.Write([]byte(`{"data":{"id":"u1","fullName":"Kim","email":"kim@example.com"}}`))
		case path == "/v1/users" || path == "/v1/groups" || path == "/v1/people" || path == "/v1/companies":
			_, _ = w.Write([]byte(`{"data":{"items":[{"id":"i1","name":"Acme","fullName":"Kim","email":"kim@example.com"}],"pagination":{"nextLink":"https://api.folk.app/v1/people?cursor=c2"}}}`))
		case strings.Contains(path, "/custom-fields/"):
			_, _ = w.Write([]byte(`{"data":{"items":[{"name":"Stage","type":"select"}]}}`))
		case method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"data":{"id":"i1"}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"id":"i1","name":"Acme","fullName":"Kim","email":"kim@example.com","groups":[{"id":"g1","name":"Team"}]}}`))
		}
	})

	out, err := folkExecute(e, "folk.get_current_user", nil)
	if err != nil || path != "/v1/users/me" || auth != "Bearer folk-secret" || out.(map[string]any)["user"].(map[string]any)["email"] != "kim@example.com" {
		t.Fatalf("get_current_user: %v %s %s %#v", err, path, auth, out)
	}

	out, err = folkExecute(e, "folk.list_users", map[string]any{"limit": 10, "cursor": "c1"})
	if err != nil || query != "cursor=c1&limit=10" || out.(map[string]any)["pagination"].(map[string]any)["nextCursor"] != "c2" {
		t.Fatalf("list_users: %v %s %#v", err, query, out)
	}

	_, err = folkExecute(e, "folk.get_user", map[string]any{"userId": "u/1"})
	if err != nil || path != "/v1/users/u%2F1" {
		t.Fatalf("get_user: %v %s", err, path)
	}

	_, err = folkExecute(e, "folk.list_groups", nil)
	if err != nil || path != "/v1/groups" {
		t.Fatalf("list_groups: %v %s", err, path)
	}

	out, err = folkExecute(e, "folk.list_group_custom_fields", map[string]any{"groupId": "g1", "entityType": "person"})
	if err != nil || path != "/v1/groups/g1/custom-fields/person" || len(out.(map[string]any)["customFields"].([]any)) != 1 {
		t.Fatalf("list_group_custom_fields: %v %s %#v", err, path, out)
	}

	_, err = folkExecute(e, "folk.list_people", map[string]any{"filter": map[string]any{"emails": "kim@example.com"}})
	if err != nil || path != "/v1/people" || query != "filter%5Bemails%5D=kim%40example.com" {
		t.Fatalf("list_people: %v %s %s", err, path, query)
	}

	out, err = folkExecute(e, "folk.get_person", map[string]any{"personId": "p1"})
	if err != nil || out.(map[string]any)["person"].(map[string]any)["groups"].([]any)[0].(map[string]any)["name"] != "Team" {
		t.Fatalf("get_person: %v %#v", err, out)
	}

	_, err = folkExecute(e, "folk.create_person", map[string]any{"firstName": "Kim", "emails": []any{"kim@example.com"}})
	if err != nil || method != http.MethodPost || body["firstName"] != "Kim" {
		t.Fatalf("create_person: %v %s %#v", err, method, body)
	}

	_, err = folkExecute(e, "folk.update_person", map[string]any{"personId": "p1", "jobTitle": "CEO"})
	if err != nil || method != http.MethodPatch || path != "/v1/people/p1" || body["jobTitle"] != "CEO" {
		t.Fatalf("update_person: %v %s %s %#v", err, method, path, body)
	}

	out, err = folkExecute(e, "folk.delete_person", map[string]any{"personId": "p1"})
	if err != nil || method != http.MethodDelete || out.(map[string]any)["id"] != "i1" {
		t.Fatalf("delete_person: %v %s %#v", err, method, out)
	}

	_, err = folkExecute(e, "folk.list_companies", nil)
	if err != nil || path != "/v1/companies" {
		t.Fatalf("list_companies: %v %s", err, path)
	}

	out, err = folkExecute(e, "folk.get_company", map[string]any{"companyId": "c1"})
	if err != nil || out.(map[string]any)["company"].(map[string]any)["id"] != "i1" {
		t.Fatalf("get_company: %v %#v", err, out)
	}

	_, err = folkExecute(e, "folk.create_company", map[string]any{"name": "Acme", "foundationYear": 2020})
	if err != nil || method != http.MethodPost || body["name"] != "Acme" {
		t.Fatalf("create_company: %v %s %#v", err, method, body)
	}

	_, err = folkExecute(e, "folk.update_company", map[string]any{"companyId": "c1", "name": "New"})
	if err != nil || method != http.MethodPatch || path != "/v1/companies/c1" {
		t.Fatalf("update_company: %v %s %s", err, method, path)
	}

	_, err = folkExecute(e, "folk.delete_company", map[string]any{"companyId": "c1"})
	if err != nil || method != http.MethodDelete || path != "/v1/companies/c1" {
		t.Fatalf("delete_company: %v %s %s", err, method, path)
	}
}

func TestFolkExecutorValidation(t *testing.T) {
	t.Parallel()
	e := folkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := folkExecute(e, "folk.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"folk.get_user", map[string]any{}},
		{"folk.list_group_custom_fields", map[string]any{"groupId": "g1"}},
		{"folk.get_person", map[string]any{}},
		{"folk.update_person", map[string]any{"personId": "p1"}},
		{"folk.update_company", map[string]any{"companyId": "c1"}},
	} {
		_, err = folkExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFolkExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := folkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid folk-secret"}}`))
	})
	_, err := folkExecute(e, "folk.get_current_user", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "folk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := folkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = folkExecute(e429, "folk.get_current_user", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := folkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"notdata":{}}`))
	})
	_, err = folkExecute(bad, "folk.get_current_user", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFolkExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := folkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "folk.get_current_user", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
