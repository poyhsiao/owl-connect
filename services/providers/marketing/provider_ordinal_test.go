package marketing

import (
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ordinalCredentials = `{"apiKey":"ord-secret"}`

func newOrdinalTestExecutor(t *testing.T, handler http.HandlerFunc) *ordinalExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOrdinalExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOrdinalActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"ordinal.get_workspace", map[string]any{}, "/workspace", "", `{"id":"ws-1","name":"Acme"}`},
		{"ordinal.list_scheduling_profiles", map[string]any{}, "/profiles/scheduling", "", `[{"id":"sp-1"}]`},
		{"ordinal.list_engagement_profiles", map[string]any{}, "/profiles/engagement", "", `[{"id":"ep-1"}]`},
		{"ordinal.list_users", map[string]any{}, "/users", "", `[{"id":"u-1"}]`},
		{"ordinal.list_labels", map[string]any{}, "/labels", "", `{"labels":[{"id":"l-1"}]}`},
		{
			"ordinal.list_posts",
			map[string]any{"limit": 2, "ids": []any{"p1", "p2"}, "status": "published"},
			"/posts", "ids=p1%2Cp2&limit=2&status=published",
			`{"posts":[{"id":"p1"}],"nextCursor":"c2","hasMore":true}`,
		},
		{"ordinal.get_post", map[string]any{"id": "p1"}, "/posts/p1", "", `{"post":{"id":"p1"}}`},
		{
			"ordinal.list_ideas",
			map[string]any{"channel": "linkedin", "limit": 3},
			"/ideas", "channel=linkedin&limit=3",
			`{"ideas":[{"id":"i1"}],"nextCursor":null,"hasMore":false}`,
		},
		{"ordinal.get_idea", map[string]any{"id": "i1"}, "/ideas/i1", "", `{"idea":{"id":"i1"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newOrdinalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer ord-secret" {
					t.Errorf("missing bearer auth")
				}
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: ordinalCredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("Execute: %v, out=%v", err, out)
			}
		})
	}
}

func TestOrdinalValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOrdinalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"UNAUTHORIZED","message":"ord-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"ordinal.get_post", map[string]any{}},
		{"ordinal.get_idea", map[string]any{}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: ordinalCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "ordinal.get_workspace", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ordinal.get_workspace", Credentials: ordinalCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ord-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ordinal.unknown", Credentials: ordinalCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOrdinalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":"TOO_MANY_REQUESTS","message":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "ordinal.get_workspace", Credentials: ordinalCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
