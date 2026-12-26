package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const breezyHRTestCredentials = `{"apiKey":"breezy-token"}`

func newBreezyHRTestExecutor(t *testing.T, handler http.HandlerFunc) *breezyHRExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBreezyHRExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func breezyHRExecute(executor *breezyHRExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBreezyHRActions(t *testing.T) {
	t.Parallel()

	var method, path, authorization string
	var query url.Values
	response := `[]`
	executor := newBreezyHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization, query = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, response)
	})

	response = `[{"_id":"c1","name":"Acme"}]`
	out, err := breezyHRExecute(executor, "breezy_hr.list_companies", nil, breezyHRTestCredentials)
	if err != nil {
		t.Fatalf("list_companies: %v", err)
	}
	if method != http.MethodGet || path != "/companies" || authorization != "breezy-token" {
		t.Fatalf("request = %s %s auth=%s", method, path, authorization)
	}
	if len(out.(map[string]any)["companies"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"_id":"u1","name":"Ada"}`
	if _, err := breezyHRExecute(executor, "breezy_hr.get_current_user", nil, breezyHRTestCredentials); err != nil || path != "/user" {
		t.Fatalf("get_current_user: path=%s err=%v", path, err)
	}

	response = `{"_id":"c1","name":"Acme"}`
	if _, err := breezyHRExecute(executor, "breezy_hr.get_company", map[string]any{"companyId": "c1"}, breezyHRTestCredentials); err != nil || path != "/company/c1" {
		t.Fatalf("get_company: path=%s err=%v", path, err)
	}

	response = `[{"_id":"p1","name":"Engineer"}]`
	out, err = breezyHRExecute(executor, "breezy_hr.list_positions", map[string]any{
		"companyId": "c1",
		"state":     "published",
		"pageSize":  float64(20),
		"page":      float64(1),
		"sort":      "updated",
	}, breezyHRTestCredentials)
	if err != nil {
		t.Fatalf("list_positions: %v", err)
	}
	if path != "/company/c1/positions" {
		t.Fatalf("list_positions path = %s", path)
	}
	for key, want := range map[string]string{"state": "published", "page_size": "20", "page": "1", "sort": "updated"} {
		if got := query.Get(key); got != want {
			t.Fatalf("query[%s] = %q, want %q", key, got, want)
		}
	}
	if len(out.(map[string]any)["positions"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"_id":"p1","name":"Engineer"}`
	if _, err := breezyHRExecute(executor, "breezy_hr.get_position", map[string]any{"companyId": "c1", "positionId": "p1"}, breezyHRTestCredentials); err != nil || path != "/company/c1/position/p1" {
		t.Fatalf("get_position: path=%s err=%v", path, err)
	}

	response = `[{"_id":"ca1","name":"Ada"}]`
	out, err = breezyHRExecute(executor, "breezy_hr.list_position_candidates", map[string]any{
		"companyId": "c1", "positionId": "p1", "pageSize": float64(10), "page": float64(2), "sort": "updated",
	}, breezyHRTestCredentials)
	if err != nil || path != "/company/c1/position/p1/candidates" {
		t.Fatalf("list_position_candidates: path=%s err=%v", path, err)
	}
	if query.Get("page_size") != "10" || query.Get("page") != "2" {
		t.Fatalf("query = %v", query)
	}
	if len(out.(map[string]any)["candidates"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"_id":"ca1","name":"Ada"}`
	if _, err := breezyHRExecute(executor, "breezy_hr.get_candidate", map[string]any{"companyId": "c1", "positionId": "p1", "candidateId": "ca1"}, breezyHRTestCredentials); err != nil || path != "/company/c1/position/p1/candidate/ca1" {
		t.Fatalf("get_candidate: path=%s err=%v", path, err)
	}

	response = `[{"_id":"ca1","name":"Ada"}]`
	out, err = breezyHRExecute(executor, "breezy_hr.search_candidates_by_email", map[string]any{"companyId": "c1", "emailAddress": "Ada@Example.com"}, breezyHRTestCredentials)
	if err != nil || path != "/company/c1/candidates/search" || query.Get("email_address") != "ada@example.com" {
		t.Fatalf("search_candidates_by_email: path=%s query=%v err=%v", path, query, err)
	}
	if len(out.(map[string]any)["candidates"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
}

func TestBreezyHRInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBreezyHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"breezy_hr.get_company", map[string]any{}},
		{"breezy_hr.get_company", map[string]any{"companyId": "  "}},
		{"breezy_hr.get_position", map[string]any{"companyId": "c1"}},
		{"breezy_hr.get_candidate", map[string]any{"companyId": "c1", "positionId": "p1"}},
		{"breezy_hr.search_candidates_by_email", map[string]any{"companyId": "c1"}},
		{"breezy_hr.list_positions", map[string]any{"companyId": "c1", "page": "1"}},
	} {
		_, err := breezyHRExecute(executor, test.action, test.input, breezyHRTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := breezyHRExecute(executor, "breezy_hr.unknown", nil, breezyHRTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBreezyHRUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", http.StatusInternalServerError, `oops`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "provider_error"},
		{"forbidden", http.StatusForbidden, ``, "provider_error"},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBreezyHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := breezyHRExecute(executor, "breezy_hr.list_companies", nil, breezyHRTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestBreezyHRUpstreamErrorsRedactSecret(t *testing.T) {
	t.Parallel()

	executor := newBreezyHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid breezy-token"}}`)
	})
	_, err := breezyHRExecute(executor, "breezy_hr.list_companies", nil, breezyHRTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "breezy-token") {
		t.Fatalf("upstream error leaked credential: %v", err)
	}
}

func TestBreezyHRInvalidPayload(t *testing.T) {
	t.Parallel()

	for _, body := range []string{`{}`, `"text"`} {
		executor := newBreezyHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := breezyHRExecute(executor, "breezy_hr.list_companies", nil, breezyHRTestCredentials)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestBreezyHRCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBreezyHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "  ", "not json", `{"apiKey":"  "}`} {
		_, err := breezyHRExecute(executor, "breezy_hr.list_companies", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBreezyHRQueryIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newBreezyHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"_id":"u1","name":"Ada"}`)
	})
	identity, err := executor.QueryIdentity(context.Background(), breezyHRTestCredentials)
	if err != nil || identity != "u1" {
		t.Fatalf("identity = %q, err = %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), breezyHRTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
