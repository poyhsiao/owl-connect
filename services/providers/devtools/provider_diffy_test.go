package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const diffyTestCredentials = `{"apiKey":"diffy-secret"}`

func newDiffyTestExecutor(t *testing.T, handler http.HandlerFunc) *diffyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &diffyExecutor{client: server.Client(), baseURL: server.URL + "/"}
}

func TestDiffyActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action  string
		path    string
		wantKey string
		input   map[string]any
	}{
		{"diffy.list_projects", "/projects", "projects", map[string]any{}},
		{"diffy.get_project", "/projects/1", "project", map[string]any{"projectId": 1}},
		{"diffy.list_screenshots", "/projects/1/screenshots", "screenshots", map[string]any{"projectId": 1}},
		{"diffy.get_screenshot", "/snapshots/2", "screenshot", map[string]any{"screenshotId": 2}},
		{"diffy.list_diffs", "/projects/1/diffs?page=0", "diffs", map[string]any{"projectId": 1}},
		{"diffy.get_diff", "/diffs/3", "diff", map[string]any{"diffId": 3}},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDiffyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/auth/key" {
					body, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(body), `"key":"diffy-secret"`) {
						t.Errorf("auth body = %s", body)
					}
					_, _ = io.WriteString(w, `{"token":"exchange-token"}`)
					return
				}
				if r.Method != http.MethodGet || r.URL.RequestURI() != test.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), test.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer exchange-token" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, `{"projects":[{"id":1}],"screenshotsForDiff":[{"id":2}],"diffs":[{"id":3}]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: diffyTestCredentials, Input: test.input,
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

func TestDiffyValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDiffyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/key" {
			_, _ = io.WriteString(w, `{"token":"derived-diffy-secret"}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"denied diffy-secret derived-diffy-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "diffy.list_projects", Credentials: diffyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "diffy-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "diffy.get_project", Credentials: diffyTestCredentials, Input: map[string]any{"projectId": 0},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "diffy.list_projects", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
