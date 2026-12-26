package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const practitestTestCredentials = `{"apiKey":"practitest-secret"}`

func newPractitestTestExecutor(t *testing.T, handler http.HandlerFunc) *practitestExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPractitestExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPractitestActions(t *testing.T) {
	t.Parallel()

	listPayload := `{"data":[{"id":"1"}],"meta":{"current-page":1,"total-pages":1,"total-count":1}}`
	singlePayload := `{"data":{"id":"1","name":"Test"}}`

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		output string
	}{
		{"practitest.list_projects", map[string]any{"page": float64(2), "pageSize": float64(10)}, http.MethodGet, "/projects.json", "page%5Bnumber%5D=2&page%5Bsize%5D=10", listPayload},
		{"practitest.get_project", map[string]any{"projectId": "p1"}, http.MethodGet, "/projects/p1.json", "", singlePayload},
		{"practitest.list_tests", map[string]any{"projectId": "p1", "nameLike": "login"}, http.MethodGet, "/projects/p1/tests.json", "name_like=login", listPayload},
		{"practitest.create_test", map[string]any{"projectId": "p1", "name": "New"}, http.MethodPost, "/projects/p1/tests.json", "", singlePayload},
		{"practitest.get_test", map[string]any{"projectId": "p1", "testId": "t1", "relationships": true}, http.MethodGet, "/projects/p1/tests/t1.json", "relationships=true", singlePayload},
		{"practitest.update_test", map[string]any{"projectId": "p1", "testId": "t1", "name": "Updated"}, http.MethodPut, "/projects/p1/tests/t1.json", "", singlePayload},
		{"practitest.delete_test", map[string]any{"projectId": "p1", "testId": "t1"}, http.MethodDelete, "/projects/p1/tests/t1.json", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query, token string
			var body map[string]any
			executor := newPractitestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query, token = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("PTToken")
				if r.Method == http.MethodPost || r.Method == http.MethodPut {
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				if tc.output != "" {
					_, _ = io.WriteString(w, tc.output)
				} else {
					w.WriteHeader(http.StatusNoContent)
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: practitestTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || token != "practitest-secret" || out == nil {
				t.Fatalf("%s %s?%s token=%q out=%#v", method, path, query, token, out)
			}
			if tc.action == "practitest.create_test" {
				data, _ := body["data"].(map[string]any)
				attributes, _ := data["attributes"].(map[string]any)
				if attributes["name"] != "New" || data["type"] != "tests" {
					t.Fatalf("body = %#v", body)
				}
			}
		})
	}
}

func TestPractitestValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPractitestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"errors":[{"detail":"practitest-secret rejected"}]}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"practitest.get_project", map[string]any{}},
		{"practitest.list_tests", map[string]any{}},
		{"practitest.get_test", map[string]any{"projectId": "p1"}},
		{"practitest.create_test", map[string]any{"projectId": "p1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: practitestTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "practitest.unknown", Credentials: practitestTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "practitest.list_projects", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "practitest.list_projects", Credentials: practitestTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "practitest-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPractitestTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "practitest.list_projects", Credentials: practitestTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
