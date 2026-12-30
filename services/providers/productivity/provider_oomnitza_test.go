package productivity

import (
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newOomnitzaTestExecutor(t *testing.T, handler http.HandlerFunc) *oomnitzaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOomnitzaExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func oomnitzaCredentials(baseURL string) string {
	return `{"apiKey":"oomnitza-secret","baseUrl":"` + baseURL + `"}`
}

func TestOomnitzaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{
			"oomnitza.list_assets",
			map[string]any{"limit": 2, "skip": 1, "filter": "name eq a", "sortBy": "name", "fields": []any{"id", "name"}, "includeDeleted": true},
			"/api/v3/assets", "fields=id%2Cname&filter=name+eq+a&include_deleted=1&limit=2&skip=1&sortby=name",
			`{"assets":[{"id":"1"}]}`,
		},
		{"oomnitza.get_asset", map[string]any{"id": "a/b", "includeDeleted": true}, "/api/v3/assets/a%2Fb", "include_deleted=1", `{"id":"a/b"}`},
		{"oomnitza.list_users", map[string]any{"limit": 3}, "/api/v3/users", "limit=3", `[{"username":"alice"}]`},
		{"oomnitza.get_user", map[string]any{"username": "alice"}, "/api/v3/users/alice", "", `{"username":"alice"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newOomnitzaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization2") != "oomnitza-secret" {
					t.Errorf("missing Authorization2 header")
				}
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(allowPrivateTestContext(t.Context()), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: oomnitzaCredentials("https://oomnitza.example.com"),
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}

	executor := newOomnitzaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("identify must not call upstream")
	})
	out, err := executor.Execute(allowPrivateTestContext(t.Context()), contract.ExecuteRequest{
		ActionID: "oomnitza.identify", Credentials: oomnitzaCredentials("https://oomnitza.example.com"),
	})
	if err != nil {
		t.Fatalf("identify: %v", err)
	}
	scope, ok := out.(map[string]any)
	if !ok || scope["host"] != "oomnitza.example.com" || scope["validationEndpoint"] != "/api/v3/assets" {
		t.Fatalf("identify = %v", out)
	}
}

func TestOomnitzaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOomnitzaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"oomnitza-secret rejected"}`))
	})
	credentials := oomnitzaCredentials("https://oomnitza.example.com")

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"oomnitza.get_asset", map[string]any{}},
		{"oomnitza.get_user", map[string]any{}},
	} {
		_, err := executor.Execute(allowPrivateTestContext(t.Context()), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{
		"", "not-json", `{"apiKey":"oomnitza-secret"}`,
		`{"apiKey":"oomnitza-secret","baseUrl":"http://oomnitza.example.com"}`,
		`{"apiKey":"oomnitza-secret","baseUrl":"https://user:pass@oomnitza.example.com"}`,
	} {
		_, err := executor.Execute(allowPrivateTestContext(t.Context()), contract.ExecuteRequest{
			ActionID: "oomnitza.list_assets", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(allowPrivateTestContext(t.Context()), contract.ExecuteRequest{
		ActionID: "oomnitza.list_assets", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "oomnitza-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(allowPrivateTestContext(t.Context()), contract.ExecuteRequest{
		ActionID: "oomnitza.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOomnitzaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(allowPrivateTestContext(t.Context()), contract.ExecuteRequest{
		ActionID: "oomnitza.list_assets", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
