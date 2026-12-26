package security

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const certnTestCredentials = `{"apiKey":"test-key","region":"ca"}`

func newCertnTestExecutor(t *testing.T, handler http.HandlerFunc) *certnExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCertnExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCertnListAndGetCases(t *testing.T) {
	t.Parallel()

	var authorization, query string
	executor := newCertnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		switch r.URL.Path {
		case "/api/public/cases/":
			query = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"results":[{"id":"case_1"}],"pagination":{"current_page":2,"next_page":null}}`)
		case "/api/public/cases/case_1/":
			_, _ = io.WriteString(w, `{"id":"case_1","status":"complete"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"missing"}`)
		}
	})
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "certn.list_cases",
		Input: map[string]any{
			"page":            float64(2),
			"pageSize":        float64(10),
			"emailAddress":    "a@example.com",
			"groupIds":        []any{"g1", "g2"},
			"overallStatuses": []any{"complete"},
			"tags":            []any{"vip"},
			"checkTypes":      []any{"criminal_record_check_v1"},
		},
		Credentials: certnTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_cases: %v", err)
	}
	if authorization != "Api-Key test-key" {
		t.Fatalf("authorization = %q", authorization)
	}
	wantQuery := "check_type=criminal_record_check_v1&email_address=a%40example.com&group=g1&group=g2&overall_status=complete&page=2&page_size=10&tag=vip"
	if query != wantQuery {
		t.Fatalf("query = %q, want %q", query, wantQuery)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["current_page"] != float64(2) {
		t.Fatalf("pagination = %#v", pagination)
	}
	cases := out.(map[string]any)["cases"].([]any)
	if cases[0].(map[string]any)["id"] != "case_1" {
		t.Fatalf("cases = %#v", cases)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.get_case", Input: map[string]any{"id": "case_1"}, Credentials: certnTestCredentials})
	if err != nil || out.(map[string]any)["case"].(map[string]any)["status"] != "complete" {
		t.Fatalf("get_case = %#v, %v", out, err)
	}
}

func TestCertnQueriesAndLegacyPagination(t *testing.T) {
	t.Parallel()

	var query string
	executor := newCertnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Path + "?" + r.URL.RawQuery
		_, _ = io.WriteString(w, `{"results":[],"count":0,"next":null,"previous":"/api/public/users/?page=0"}`)
	})
	ctx := context.Background()

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "certn.list_users",
		Input:       map[string]any{"email": "a@example.com", "fullName": "A", "groupIds": []any{"g1"}, "id": "u1", "isActive": false, "roles": []any{"admin"}},
		Credentials: certnTestCredentials,
	}); err != nil {
		t.Fatalf("list_users: %v", err)
	}
	if query != "/api/public/users/?email=a%40example.com&full_name=A&group=g1&id=u1&is_active=false&role=admin" {
		t.Fatalf("users query = %q", query)
	}

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.list_events", Input: map[string]any{"page": float64(1), "lastProcessedEventId": "e1"}, Credentials: certnTestCredentials})
	if err != nil {
		t.Fatalf("list_events: %v", err)
	}
	if query != "/api/public/events/?last_processed_event_id=e1&page=1" {
		t.Fatalf("events query = %q", query)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["count"] != float64(0) || pagination["next"] != nil {
		t.Fatalf("legacy pagination = %#v", pagination)
	}

	for _, action := range []string{"certn.list_groups", "certn.list_packages", "certn.list_tags", "certn.list_questionnaires"} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: map[string]any{"page": float64(1), "pageSize": float64(5)}, Credentials: certnTestCredentials}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	for _, action := range []string{"certn.get_user", "certn.get_group"} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: map[string]any{"id": "abc"}, Credentials: certnTestCredentials}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
}

func TestCertnErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	payload := `{"results":[],"pagination":{}}`
	executor := newCertnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"detail":"denied"}`)
			return
		}
		_, _ = io.WriteString(w, payload)
	})
	ctx := context.Background()

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.get_case", Credentials: certnTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	payload = `{"results":"not-an-array"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.list_cases", Credentials: certnTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.list_cases", Credentials: certnTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusUnprocessableEntity
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.list_cases", Credentials: certnTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)

	status = http.StatusInternalServerError
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.list_cases", Credentials: certnTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	for _, credentials := range []string{`{}`, `{"apiKey":"key"}`, `{"apiKey":"key","region":"mars"}`, `not-json`} {
		_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "certn.list_cases", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestCertnProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":"key"}`, `{"apiKey":"key","region":"mars"}`} {
		_, err := NewCertnProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/api/public/cases/", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCertnProxyRestrictsEndpoints(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/public/admin/"},
		{http.MethodPost, "/api/public/cases/"},
		{http.MethodDelete, "/api/public/cases/case_1/"},
		{http.MethodGet, "/api/private/cases/"},
		{http.MethodGet, "/api/public/cases/?admin=true"},
		{http.MethodGet, "/api/public/cases/#frag"},
		{http.MethodGet, "/api/public/cases/..%2Fadmin"},
		{http.MethodGet, "/api/public/cases/..%2e/admin/"},
		{http.MethodGet, "/api/public/cases/%2e%2e/admin/"},
		{http.MethodGet, "/api/public/cases/%5cadmin"},
		{http.MethodGet, "https://evil.example/api/public/cases/"},
	} {
		_, err := NewCertnProxy().Proxy(context.Background(), contract.ProxyRequest{
			Method:      test.method,
			Path:        test.path,
			Credentials: certnTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestCertnIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newCertnTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"detail":"bad key"}`)
			return
		}
		_, _ = io.WriteString(w, `{"results":[],"pagination":{}}`)
	})

	identity, err := executor.QueryIdentity(context.Background(), certnTestCredentials)
	if err != nil || identity != "certn:ca" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusForbidden
	_, err = executor.QueryIdentity(context.Background(), certnTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
