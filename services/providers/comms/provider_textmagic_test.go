package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const textmagicTestCredentials = `{"apiKey":"textmagic-secret","username":"alice"}`

func newTextmagicTestExecutor(t *testing.T, handler http.HandlerFunc) *textmagicExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTextmagicExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTextmagicActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "textmagic.get_current_user", wantPath: "/user"},
		{action: "textmagic.send_message", input: map[string]any{"text": "hi", "phones": []any{"+15551234567", "+15557654321"}}, wantMethod: http.MethodPost, wantPath: "/messages", wantBody: map[string]any{"text": "hi", "phones": "+15551234567,+15557654321"}},
		{action: "textmagic.list_contacts", input: map[string]any{"limit": float64(10)}, wantPath: "/contacts", wantQuery: map[string]string{"limit": "10"}},
		{action: "textmagic.get_contact", input: map[string]any{"id": float64(5)}, wantPath: "/contacts/5"},
		{action: "textmagic.list_lists", input: map[string]any{"favoriteOnly": true}, wantPath: "/lists", wantQuery: map[string]string{"favoriteOnly": "true"}},
		{action: "textmagic.create_list", input: map[string]any{"name": "VIP"}, wantMethod: http.MethodPost, wantPath: "/lists", wantBody: map[string]any{"name": "VIP"}},
		{action: "textmagic.list_templates", input: map[string]any{"page": float64(2)}, wantPath: "/templates", wantQuery: map[string]string{"page": "2"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTextmagicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Basic YWxpY2U6dGV4dG1hZ2ljLXNlY3JldA==" {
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
				}
				_, _ = w.Write([]byte(`{"id":1}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: textmagicTestCredentials, Input: tc.input,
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

func TestTextmagicValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTextmagicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"textmagic-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textmagic.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textmagic.get_current_user", Credentials: `{"apiKey":"textmagic-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textmagic.get_contact", Credentials: textmagicTestCredentials, Input: map[string]any{"id": float64(-1)}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textmagic.send_message", Credentials: textmagicTestCredentials, Input: map[string]any{"text": "hi"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textmagic.get_current_user", Credentials: textmagicTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "textmagic-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textmagic.unknown", Credentials: textmagicTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
