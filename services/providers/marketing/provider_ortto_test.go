package marketing

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const orttoCredentials = `{"apiKey":"ortto-secret"}`

func newOrttoTestExecutor(t *testing.T, handler http.HandlerFunc) *orttoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOrttoExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOrttoActions(t *testing.T) {
	t.Parallel()

	bodies := map[string]map[string]any{}
	executor := newOrttoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("x-api-key") != "ortto-secret" {
			t.Errorf("bad request: %s %q", r.Method, r.Header.Get("x-api-key"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/v1/person/get":
			_, _ = io.WriteString(w, `{"contacts":[{"id":"c1"}],"meta":{"total_contacts":1},"offset":0,"next_offset":null,"cursor_id":"cur1","has_more":false}`)
		case "/v1/person/get-by-ids":
			_, _ = io.WriteString(w, `{"contacts":[{"id":"c1"}]}`)
		case "/v1/person/merge":
			_, _ = io.WriteString(w, `{"contacts":[{"id":"c2"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
		bodies[r.URL.Path] = body
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"ortto.list_people", map[string]any{"limit": 5, "cursor_id": "cur0"}, "/v1/person/get"},
		{"ortto.get_people_by_ids", map[string]any{"contact_ids": []any{"c1"}}, "/v1/person/get-by-ids"},
		{"ortto.merge_people", map[string]any{"people": []any{"c1", "c2"}}, "/v1/person/merge"},
	} {
		out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: orttoCredentials,
		})
		if err != nil || out == nil {
			t.Fatalf("%s: %v, out=%v", tc.action, err, out)
		}
		if bodies[tc.path] == nil {
			t.Fatalf("%s did not forward body", tc.action)
		}
	}

	out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ortto.list_people", Input: map[string]any{"limit": 1}, Credentials: orttoCredentials,
	})
	if err != nil || out.(map[string]any)["cursor_id"] != "cur1" {
		t.Fatalf("list_people normalized = %v, %v", out, err)
	}
}

func TestOrttoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOrttoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"ortto-secret rejected"}`))
	})

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "ortto.list_people", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ortto.list_people", Credentials: `{"apiKey":"ortto-secret","region":"mars"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ortto.list_people", Credentials: orttoCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ortto-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ortto.unknown", Credentials: orttoCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOrttoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ortto.list_people", Credentials: orttoCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
