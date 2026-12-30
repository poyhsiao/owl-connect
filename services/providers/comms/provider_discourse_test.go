package comms

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const discourseTestCredentials = `{"apiKey":"dc-secret","apiUsername":"alice"}`

func newDiscourseTestExecutor(t *testing.T, handler http.HandlerFunc) *discourseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &discourseExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDiscourseActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action    string
		method    string
		path      string
		input     map[string]any
		wantQuery string
		wantBody  string
		response  string
		wantKey   string
	}{
		{"discourse.list_latest_topics", http.MethodGet, "/latest.json", map[string]any{"perPage": 5}, "per_page=5", "", `{"topic_list":{"topics":[{"id":1,"title":"Hi"}]}}`, "topics"},
		{"discourse.list_categories", http.MethodGet, "/categories.json", map[string]any{}, "", "", `{"category_list":{"categories":[{"id":1,"name":"General"}]}}`, "categories"},
		{"discourse.list_category_topics", http.MethodGet, "/c/general/1.json", map[string]any{"slug": "general", "categoryId": 1}, "", "", `{"topic_list":{"topics":[]}}`, "topics"},
		{"discourse.get_topic", http.MethodGet, "/t/1.json", map[string]any{"topicId": 1}, "", "", `{"id":1,"title":"Hi","post_stream":{"posts":[{"id":9}]}}`, "topic"},
		{"discourse.search", http.MethodGet, "/search.json", map[string]any{"query": "go"}, "q=go", "", `{"posts":[{"id":1}],"topics":[],"users":[]}`, "posts"},
		{"discourse.create_topic", http.MethodPost, "/posts.json", map[string]any{"title": "New", "raw": "Hello"}, "", `"title":"New"`, `{"id":10,"topic_id":2}`, "post"},
		{"discourse.create_post", http.MethodPost, "/posts.json", map[string]any{"topicId": 2, "raw": "Reply"}, "", `"topic_id":2`, `{"id":11,"topic_id":2}`, "post"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDiscourseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				if r.Header.Get("api-key") != "dc-secret" || r.Header.Get("api-username") != "alice" {
					t.Errorf("auth headers = %q / %q", r.Header.Get("api-key"), r.Header.Get("api-username"))
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: discourseTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDiscourseValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDiscourseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"errors":["bad dc-secret"]}`)
	})
	_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID: "discourse.list_latest_topics", Credentials: discourseTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "dc-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID: "discourse.get_topic", Credentials: discourseTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID: "discourse.list_latest_topics", Credentials: `{"apiKey":"dc-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
