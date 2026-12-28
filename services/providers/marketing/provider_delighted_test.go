package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const delightedTestCredentials = `{"apiKey":"delighted-secret"}`

func newDelightedTestExecutor(t *testing.T, handler http.HandlerFunc) *delightedExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDelightedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDelightedActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantBody             bool
		response             string
		wantField            string
	}{
		{"delighted.create_or_update_person", http.MethodPost, "/people.json", map[string]any{"email": "ada@example.com", "name": "Ada"}, nil, true, `{"id":"p1","email":"ada@example.com"}`, "person"},
		{"delighted.list_people", http.MethodGet, "/people.json", map[string]any{"email": "ada@example.com"}, map[string]string{"email": "ada@example.com"}, false, `[{"id":"p1"}]`, "people"},
		{"delighted.list_unsubscribed_people", http.MethodGet, "/unsubscribes.json", map[string]any{"per_page": float64(20)}, map[string]string{"per_page": "20", "page": "1"}, false, `[{"id":"u1"}]`, "unsubscribes"},
		{"delighted.list_bounced_people", http.MethodGet, "/bounces.json", nil, map[string]string{"per_page": "20", "page": "1"}, false, `[{"id":"b1"}]`, "bounces"},
		{"delighted.unsubscribe_person", http.MethodPost, "/unsubscribes.json", map[string]any{"person_email": "ada@example.com"}, nil, true, `{"ok":true}`, "ok"},
		{"delighted.delete_person", http.MethodDelete, "/people/email:ada@example.com", map[string]any{"email": "ada@example.com"}, nil, false, `{"ok":true}`, "ok"},
		{"delighted.list_survey_responses", http.MethodGet, "/survey_responses.json", nil, map[string]string{"per_page": "20", "page": "1"}, false, `[{"id":"r1"}]`, "responses"},
		{"delighted.get_metrics", http.MethodGet, "/metrics.json", nil, nil, false, `{"nps":42}`, "metrics"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDelightedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: delightedTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Basic ZGVsaWdodGVkLXNlY3JldDo=" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			if tc.wantBody && len(gotBody) == 0 {
				t.Error("expected JSON body")
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDelightedValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDelightedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid delighted-secret"}`)
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"delighted.create_or_update_person", map[string]any{}},
		{"delighted.create_or_update_person", map[string]any{"channel": "sms", "email": "a@b.c"}},
		{"delighted.list_people", map[string]any{"email": "a@b.c", "phone_number": "123"}},
		{"delighted.delete_person", map[string]any{}},
		{"delighted.delete_person", map[string]any{"email": "a@b.c", "id": "p1"}},
		{"delighted.unsubscribe_person", map[string]any{}},
		{"delighted.unsubscribe_person", map[string]any{"person_email": "   "}},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: delightedTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "delighted.get_metrics", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "delighted.unknown", Credentials: delightedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "delighted.get_metrics", Credentials: delightedTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "delighted-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestDelightedNonObjectResponses(t *testing.T) {
	t.Parallel()

	for _, response := range []string{`null`, `[]`, `"text"`, `42`} {
		executor := newDelightedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, response)
		})
		for _, action := range []string{"delighted.create_or_update_person", "delighted.get_metrics", "delighted.unsubscribe_person"} {
			input := map[string]any{"person_email": "ada@example.com"}
			if action == "delighted.create_or_update_person" {
				input = map[string]any{"email": "ada@example.com"}
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Input: input, Credentials: delightedTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "provider_error")
		}
	}
}
