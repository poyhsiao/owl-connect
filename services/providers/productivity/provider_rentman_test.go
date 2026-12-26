package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rentmanTestCredentials = `{"apiKey":"rentman-secret"}`

func newRentmanTestExecutor(t *testing.T, handler http.HandlerFunc) *rentmanExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRentmanExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRentmanActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		wantItem  bool
	}{
		{action: "rentman.list_contacts", input: map[string]any{"limit": float64(10), "filters": map[string]any{"name": "Ada"}}, wantPath: "/contacts", wantQuery: map[string]string{"limit": "10", "name": "Ada"}},
		{action: "rentman.get_contact", input: map[string]any{"id": float64(12)}, wantPath: "/contacts/12", wantItem: true},
		{action: "rentman.list_contact_persons", wantPath: "/contactpersons"},
		{action: "rentman.get_contact_person", input: map[string]any{"id": float64(3)}, wantPath: "/contactpersons/3", wantItem: true},
		{action: "rentman.list_projects", input: map[string]any{"sort": "name"}, wantPath: "/projects", wantQuery: map[string]string{"sort": "name"}},
		{action: "rentman.get_project", input: map[string]any{"id": float64(7)}, wantPath: "/projects/7", wantItem: true},
		{action: "rentman.list_equipment", wantPath: "/equipment"},
		{action: "rentman.get_equipment", input: map[string]any{"id": float64(9)}, wantPath: "/equipment/9", wantItem: true},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRentmanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer rentman-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantItem {
					_, _ = w.Write([]byte(`{"data":{"id":12}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"id":12}],"itemCount":1,"limit":10,"offset":0,"next_page_url":null}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: rentmanTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestRentmanValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRentmanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"rentman-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rentman.list_contacts", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rentman.get_contact", Credentials: rentmanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rentman.list_contacts", Credentials: rentmanTestCredentials, Input: map[string]any{"filters": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rentman.list_contacts", Credentials: rentmanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rentman-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rentman.unknown", Credentials: rentmanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
