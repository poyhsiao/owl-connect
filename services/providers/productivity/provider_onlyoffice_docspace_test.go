package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const onlyofficeTestCredentials = `{"apiKey":"onlyoffice-secret","portalUrl":"https://93.184.216.34"}`

func newOnlyofficeTestExecutor(t *testing.T, handler http.HandlerFunc) *onlyofficeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOnlyofficeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/2.0/"
	return executor
}

func TestOnlyofficeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		reply  string
	}{
		{"onlyoffice_docspace.get_current_user", nil, "/api/2.0/people/@self", "", `{"response":{"id":1,"firstName":"Ada"}}`},
		{"onlyoffice_docspace.list_users", nil, "/api/2.0/people", "", `{"count":1,"response":{"employees":[{"id":1}]}}`},
		{"onlyoffice_docspace.get_user", map[string]any{"userId": "1"}, "/api/2.0/people/1", "", `{"response":{"id":1}}`},
		{"onlyoffice_docspace.list_rooms", map[string]any{"count": 5, "search": "team"}, "/api/2.0/files/rooms", "count=5&filterValue=team", `{"count":1,"response":{"folders":[{"id":2}]}}`},
		{"onlyoffice_docspace.get_room", map[string]any{"roomId": 2}, "/api/2.0/files/rooms/2", "", `{"response":{"id":2}}`},
		{"onlyoffice_docspace.get_folder_contents", map[string]any{"folderId": 3, "count": 10}, "/api/2.0/files/3", "count=10", `{"count":1,"response":{"files":[{"id":4}],"folders":[],"current":{"id":3}}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOnlyofficeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != "Bearer onlyoffice-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.reply))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: onlyofficeTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOnlyofficeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOnlyofficeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"onlyoffice-secret denied"}}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"onlyoffice_docspace.get_room", map[string]any{"roomId": 0}},
		{"onlyoffice_docspace.get_folder_contents", nil},
		{"onlyoffice_docspace.get_folder_contents", map[string]any{"folderId": 3, "count": 101}},
		{"onlyoffice_docspace.list_rooms", map[string]any{"startIndex": -1}},
		{"onlyoffice_docspace.get_user", nil},
		{"onlyoffice_docspace.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: onlyofficeTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "onlyoffice_docspace.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onlyoffice_docspace.get_current_user",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	direct := NewOnlyofficeExecutor()
	direct.client = executor.client
	_, err = direct.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onlyoffice_docspace.get_current_user",
		Credentials: `{"apiKey":"onlyoffice-secret","portalUrl":"http://127.0.0.1"}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onlyoffice_docspace.get_current_user",
		Credentials: onlyofficeTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "onlyoffice-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
