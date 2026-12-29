package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const replyIOTestCredentials = `{"apiKey":"reply-secret"}`

func newReplyIOTestExecutor(t *testing.T, handler http.HandlerFunc) *replyIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewReplyIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestReplyIOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "reply_io.get_current_user", wantPath: "/v3/whoami"},
		{action: "reply_io.list_contacts", input: map[string]any{"top": float64(10)}, wantPath: "/v3/contacts", wantQuery: map[string]string{"top": "10"}},
		{action: "reply_io.create_contact", input: map[string]any{"email": " ada@example.com ", "firstName": "Ada"}, wantMethod: http.MethodPost, wantPath: "/v3/contacts", wantBody: map[string]any{"email": "ada@example.com", "firstName": "Ada"}},
		{action: "reply_io.get_contact", input: map[string]any{"id": "c1"}, wantPath: "/v3/contacts/c1"},
		{action: "reply_io.update_contact", input: map[string]any{"id": "c1", "firstName": "Bob"}, wantMethod: http.MethodPatch, wantPath: "/v3/contacts/c1", wantBody: map[string]any{"firstName": "Bob"}},
		{action: "reply_io.list_sequences", input: map[string]any{"skip": float64(5)}, wantPath: "/v3/sequences", wantQuery: map[string]string{"skip": "5"}},
		{action: "reply_io.get_sequence", input: map[string]any{"id": "s1"}, wantPath: "/v3/sequences/s1"},
		{action: "reply_io.start_sequence", input: map[string]any{"id": "s1"}, wantMethod: http.MethodPost, wantPath: "/v3/sequences/s1/start"},
		{action: "reply_io.pause_sequence", input: map[string]any{"id": "s1"}, wantMethod: http.MethodPost, wantPath: "/v3/sequences/s1/pause"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newReplyIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer reply-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
					if _, ok := body["id"]; ok {
						t.Errorf("body must omit id")
					}
				}
				if strings.HasPrefix(tc.action, "reply_io.list_") {
					_, _ = w.Write([]byte(`{"items":[],"hasMore":false}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"c1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: replyIOTestCredentials, Input: tc.input,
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

func TestReplyIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newReplyIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"reply-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reply_io.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reply_io.create_contact", Credentials: replyIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reply_io.get_contact", Credentials: replyIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reply_io.get_current_user", Credentials: replyIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "reply-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reply_io.unknown", Credentials: replyIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
