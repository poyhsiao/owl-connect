package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func taigaTestExecutor(server *httptest.Server) *taigaExecutor {
	return &taigaExecutor{client: server.Client()}
}

func TestTaigaNormalizesBaseURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		value   string
		private bool
		want    string
		wantErr bool
	}{
		{name: "cloud", value: "https://93.184.216.34", want: "https://93.184.216.34/api/v1"},
		{name: "trailing slash", value: "https://93.184.216.34/", want: "https://93.184.216.34/api/v1"},
		{name: "already api", value: "https://93.184.216.34/api/v1/", want: "https://93.184.216.34/api/v1"},
		{name: "custom path", value: "https://93.184.216.34/custom", want: "https://93.184.216.34/custom/api/v1"},
		{name: "http", value: "http://api.taiga.io", wantErr: true},
		{name: "query", value: "https://api.taiga.io?x=1", wantErr: true},
		{name: "credentials", value: "https://user:pass@api.taiga.io", wantErr: true},
		{name: "private blocked", value: "https://127.0.0.1", wantErr: true},
		{name: "loopback hostname blocked", value: "https://localhost", wantErr: true},
		{name: "private allowed", value: "https://127.0.0.1", private: true, want: "https://127.0.0.1/api/v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			if tt.private {
				ctx = allowPrivateTestContext(ctx)
			}
			executor := &taigaExecutor{}
			got, err := executor.normalizeBaseURL(ctx, tt.value)
			if tt.wantErr {
				providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
				return
			}
			if err != nil {
				t.Fatalf("normalizeBaseURL() = %v", err)
			}
			if got != tt.want {
				t.Fatalf("normalized = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTaigaActions(t *testing.T) {
	t.Parallel()
	var method, path, body string
	response := `{}`
	header := http.Header{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		if r.URL.Path == "/api/v1/auth" {
			_, _ = io.WriteString(w, `{"auth_token":"token"}`)
			return
		}
		if r.Header.Get("authorization") != "Bearer token" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		for name, values := range header {
			w.Header()[name] = values
		}
		_, _ = io.WriteString(w, response)
	}))
	executor := taigaTestExecutor(server)
	credentials := `{"baseUrl":"` + server.URL + `","username":"user","password":"pass"}`

	response = `[{"id":1},{"id":2}]`
	header = http.Header{"X-Paginated-By": {"50"}, "X-Pagination-Count": {"51"}, "X-Pagination-Current": {"2"}}
	out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "taiga.list_projects",
		Input:       map[string]any{"page": float64(2), "pageSize": float64(50), "member": float64(7)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if method != http.MethodGet || path != "/api/v1/projects" {
		t.Fatalf("request = %s %s", method, path)
	}
	record, _ := out.(map[string]any)
	pagination, _ := record["pagination"].(map[string]any)
	if pagination["page"] != 2 || pagination["pageSize"] != 50 || pagination["pages"] != 2 || pagination["count"] != 51 {
		t.Fatalf("pagination = %#v", pagination)
	}

	response = `{"id":7,"name":"project"}`
	header = http.Header{}
	out, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "taiga.update_project",
		Input:       map[string]any{"projectId": float64(7), "name": "renamed"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("update project: %v", err)
	}
	if method != http.MethodPatch || path != "/api/v1/projects/7" {
		t.Fatalf("request = %s %s", method, path)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatalf("body: %v", err)
	}
	if sent["name"] != "renamed" || sent["projectId"] != nil {
		t.Fatalf("body = %#v", sent)
	}
	if project, _ := out.(map[string]any)["project"].(map[string]any); project["id"] != float64(7) {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "taiga.get_project",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestTaigaIdentityAndErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	me := `{"id":9,"username":"user","full_name_display":"User Name"}`
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth":
			_, _ = io.WriteString(w, `{"auth_token":"token"}`)
		case "/api/v1/users/me":
			w.WriteHeader(status)
			_, _ = io.WriteString(w, me)
		default:
			w.WriteHeader(status)
		}
	}))
	executor := taigaTestExecutor(server)
	credentials := `{"baseUrl":"` + server.URL + `","username":"user","password":"pass"}`

	identity, err := executor.QueryIdentity(allowPrivateTestContext(context.Background()), credentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if want := "taiga:" + server.Listener.Addr().String() + ":9"; identity != want {
		t.Fatalf("identity = %q, want %q", identity, want)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(allowPrivateTestContext(context.Background()), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusNotFound
	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "taiga.get_project",
		Input:       map[string]any{"projectId": float64(7)},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
