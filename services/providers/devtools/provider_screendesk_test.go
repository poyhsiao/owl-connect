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

const screendeskTestCredentials = `{"apiKey":"screendesk-secret"}`

func newScreendeskTestExecutor(t *testing.T, handler http.HandlerFunc) *screendeskExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScreendeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestScreendeskActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		wantBody string
	}{
		{
			action: "screendesk.list_recordings",
			input:  map[string]any{"page": 2, "ticketId": "T1", "provider": "zendesk"},
			method: http.MethodGet, wantPath: "/recordings",
		},
		{
			action: "screendesk.get_recording",
			input:  map[string]any{"recordingUuid": "rec-1"},
			method: http.MethodGet, wantPath: "/recordings/rec-1",
		},
		{
			action: "screendesk.update_recording",
			input:  map[string]any{"recordingUuid": "rec-1", "title": "Updated"},
			method: http.MethodPatch, wantPath: "/recordings/rec-1", wantBody: `{"recording":{"title":"Updated"}}`,
		},
		{
			action: "screendesk.get_recording_transcript",
			input:  map[string]any{"recordingUuid": "rec-1", "page": 1},
			method: http.MethodGet, wantPath: "/recordings/rec-1/transcript",
		},
		{
			action: "screendesk.list_users",
			method: http.MethodGet, wantPath: "/users",
		},
		{
			action: "screendesk.search_user",
			input:  map[string]any{"email": "a@example.com"},
			method: http.MethodGet, wantPath: "/users/search",
		},
	}

	for _, tc := range cases {
		executor := newScreendeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.wantPath {
				t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
			}
			if r.Header.Get("Authorization") != "Bearer screendesk-secret" {
				t.Errorf("authorization = %s", r.Header.Get("Authorization"))
			}
			if tc.wantBody != "" {
				raw, _ := io.ReadAll(r.Body)
				if strings.TrimSpace(string(raw)) != tc.wantBody {
					t.Errorf("body = %s, want %s", raw, tc.wantBody)
				}
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: screendeskTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["ok"] != true {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
	}
}

func TestScreendeskValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScreendeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid token screendesk-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screendesk.list_users", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screendesk.update_recording", Credentials: screendeskTestCredentials,
		Input: map[string]any{"recordingUuid": "rec-1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screendesk.search_user", Credentials: screendeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screendesk.list_users", Credentials: screendeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "screendesk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screendesk.unknown", Credentials: screendeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
