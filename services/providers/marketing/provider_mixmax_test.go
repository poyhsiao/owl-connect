package marketing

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

const mixmaxTestCredentials = `{"apiKey":"mixmax-secret"}`

func newMixmaxTestExecutor(t *testing.T, handler http.HandlerFunc) *mixmaxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMixmaxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMixmaxActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantQuery string
		input                           map[string]any
		wantBody                        map[string]any
	}{
		{"mixmax.list_sequences", http.MethodGet, "/v1/sequences", "name=Welcome", map[string]any{"name": "Welcome"}, nil},
		{"mixmax.list_sequence_recipients", http.MethodGet, "/v1/sequences/seq-1/recipients", "limit=50", map[string]any{"sequenceId": "seq-1"}, nil},
		{"mixmax.add_sequence_recipients", http.MethodPost, "/v1/sequences/seq-1/recipients", "", map[string]any{"sequenceId": "seq-1", "recipients": []any{map[string]any{"email": "ada@example.com"}}}, map[string]any{"recipients": []any{map[string]any{"email": "ada@example.com"}}}},
		{"mixmax.search_sequence_recipients", http.MethodGet, "/v1/sequences/search", "query=ada", map[string]any{"query": "ada"}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth, gotQuery string
			var gotBody map[string]any
			executor := newMixmaxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-api-token"), r.URL.RawQuery
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"results":[]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mixmaxTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "mixmax-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if tc.wantQuery != "" && !strings.Contains(gotQuery, tc.wantQuery) {
				t.Errorf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			for key := range tc.wantBody {
				if _, ok := gotBody[key]; !ok {
					t.Errorf("body missing %q: %#v", key, gotBody)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestMixmaxValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMixmaxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad mixmax-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixmax.list_sequences", Input: map[string]any{"next": "a", "previous": "b"}, Credentials: mixmaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixmax.add_sequence_recipients", Input: map[string]any{"sequenceId": "seq-1", "recipients": []any{map[string]any{"email": "ada@example.com", "variables": map[string]any{"email": "other@example.com"}}}}, Credentials: mixmaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixmax.list_sequence_recipients", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixmax.unknown", Credentials: mixmaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mixmax.list_sequences", Credentials: mixmaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mixmax-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
