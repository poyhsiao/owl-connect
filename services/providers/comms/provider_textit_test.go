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

const textitTestCredentials = `{"apiKey":"textit-secret"}`

func newTextitTestExecutor(t *testing.T, handler http.HandlerFunc) *textitExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTextitExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTextitActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{action: "textit.get_workspace", wantPath: "/workspace.json", response: `{"uuid":"w1","name":"WS"}`, wantKey: "workspace"},
		{action: "textit.list_contacts", input: map[string]any{"cursor": "c1"}, wantPath: "/contacts.json", wantQuery: map[string]string{"cursor": "c1"}, response: `{"results":[],"next":"https://textit.com/api/v2/contacts.json?cursor=c2"}`, wantKey: "contacts"},
		{action: "textit.create_contact", input: map[string]any{"name": "Ada"}, wantMethod: http.MethodPost, wantPath: "/contacts.json", wantBody: map[string]any{"name": "Ada"}, response: `{"uuid":"c1"}`, wantKey: "contact"},
		{action: "textit.update_contact", input: map[string]any{"uuid": "c1", "name": "Ada L"}, wantMethod: http.MethodPost, wantPath: "/contacts.json", wantQuery: map[string]string{"uuid": "c1"}, wantBody: map[string]any{"name": "Ada L"}, response: `{"uuid":"c1"}`, wantKey: "contact"},
		{action: "textit.delete_contact", input: map[string]any{"uuid": "c1"}, wantMethod: http.MethodDelete, wantPath: "/contacts.json", wantQuery: map[string]string{"uuid": "c1"}, response: `{}`, wantKey: "deleted"},
		{action: "textit.list_groups", input: map[string]any{"manualOnly": true}, wantPath: "/groups.json", wantQuery: map[string]string{"manual_only": "1"}, response: `{"results":[]}`, wantKey: "groups"},
		{action: "textit.create_group", input: map[string]any{"name": "G"}, wantMethod: http.MethodPost, wantPath: "/groups.json", wantBody: map[string]any{"name": "G"}, response: `{"uuid":"g1"}`, wantKey: "group"},
		{action: "textit.update_group", input: map[string]any{"uuid": "g1", "name": "G2"}, wantMethod: http.MethodPost, wantPath: "/groups.json", wantQuery: map[string]string{"uuid": "g1"}, response: `{"uuid":"g1"}`, wantKey: "group"},
		{action: "textit.delete_group", input: map[string]any{"uuid": "g1"}, wantMethod: http.MethodDelete, wantPath: "/groups.json", wantQuery: map[string]string{"uuid": "g1"}, response: `{}`, wantKey: "deleted"},
		{action: "textit.list_messages", wantPath: "/messages.json", response: `{"results":[]}`, wantKey: "messages"},
		{action: "textit.send_message", input: map[string]any{"contact": "c1", "text": "hi"}, wantMethod: http.MethodPost, wantPath: "/messages.json", wantBody: map[string]any{"contact": "c1", "text": "hi"}, response: `{"uuid":"m1"}`, wantKey: "message"},
		{action: "textit.list_broadcasts", wantPath: "/broadcasts.json", response: `{"results":[]}`, wantKey: "broadcasts"},
		{action: "textit.send_broadcast", input: map[string]any{"groups": []any{"g1"}, "text": "hi"}, wantMethod: http.MethodPost, wantPath: "/broadcasts.json", wantBody: map[string]any{"text": "hi"}, response: `{"uuid":"b1"}`, wantKey: "broadcast"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTextitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Token textit-secret" {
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
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: textitTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTextitValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTextitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"textit-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textit.get_workspace", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textit.delete_contact", Credentials: textitTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textit.send_broadcast", Credentials: textitTestCredentials, Input: map[string]any{"text": "hi"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textit.get_workspace", Credentials: textitTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "textit-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textit.unknown", Credentials: textitTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
