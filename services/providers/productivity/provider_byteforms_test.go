package productivity

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const byteformsTestCredentials = `{"apiKey":"secret"}`

func newByteformsTestExecutor(t *testing.T, handler http.HandlerFunc) *ByteformsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &ByteformsExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestByteformsReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "list forms",
			action:  "byteforms.list_forms",
			path:    "/api/form",
			payload: `{"data":[{"id":"f1","name":"Form"}]}`,
			check: func(t *testing.T, out map[string]any) {
				if forms := out["forms"].([]any); len(forms) != 1 {
					t.Errorf("forms = %#v", forms)
				}
			},
		},
		{
			name:    "list forms without data",
			action:  "byteforms.list_forms",
			path:    "/api/form",
			payload: `{"status":"ok"}`,
			check: func(t *testing.T, out map[string]any) {
				if forms := out["forms"].([]any); len(forms) != 0 {
					t.Errorf("forms = %#v", forms)
				}
			},
		},
		{
			name:    "get form",
			action:  "byteforms.get_form",
			input:   map[string]any{"formId": "form 1"},
			path:    "/api/form/form 1",
			payload: `{"data":{"id":"f1","name":"Form"}}`,
			check: func(t *testing.T, out map[string]any) {
				if form := out["form"].(map[string]any); form["id"] != "f1" {
					t.Errorf("form = %#v", form)
				}
			},
		},
		{
			name:    "get form without data",
			action:  "byteforms.get_form",
			input:   map[string]any{"formId": "f1"},
			path:    "/api/form/f1",
			payload: `{}`,
			check: func(t *testing.T, out map[string]any) {
				if form := out["form"].(map[string]any); len(form) != 0 {
					t.Errorf("form = %#v", form)
				}
			},
		},
		{
			name:    "list responses",
			action:  "byteforms.list_form_responses",
			input:   map[string]any{"formId": "f1", "limit": 25, "order": "desc", "query": "abc", "after": "cursor-1"},
			path:    "/api/form/responses/f1",
			payload: `{"count":2,"cursor":{"after":"next","before":null},"data":[{"id":"r1"},{"id":"r2"}]}`,
			check: func(t *testing.T, out map[string]any) {
				if out["count"] != 2 {
					t.Errorf("count = %#v", out["count"])
				}
				cursor := out["cursor"].(map[string]any)
				if cursor["after"] != "next" || cursor["before"] != nil {
					t.Errorf("cursor = %#v", cursor)
				}
				if responses := out["responses"].([]any); len(responses) != 2 {
					t.Errorf("responses = %#v", responses)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var rawQuery string
			executor := newByteformsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "secret" {
					t.Errorf("Authorization = %q, want %q", got, "secret")
				}
				rawQuery = r.URL.RawQuery
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: byteformsTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.name == "list responses" {
				for _, pair := range []string{"limit=25", "order=desc", "query=abc", "after=cursor-1"} {
					if !slices.Contains(strings.Split(rawQuery, "&"), pair) {
						t.Errorf("query = %q, missing %q", rawQuery, pair)
					}
				}
			}
			test.check(t, out.(map[string]any))
		})
	}
}

func TestByteformsRejectsConflictingCursors(t *testing.T) {
	t.Parallel()

	executor := newByteformsTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("conflicting cursors must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "byteforms.list_form_responses",
		Credentials: byteformsTestCredentials,
		Input:       map[string]any{"formId": "f1", "after": "a", "before": "b"},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestByteformsErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, `{"status":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusNotFound},
		{http.StatusInternalServerError, `plain text`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newByteformsTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "byteforms.list_forms",
				Credentials: byteformsTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestByteformsInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newByteformsTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, action := range []string{"byteforms.get_form", "byteforms.list_form_responses"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Credentials: byteformsTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "byteforms.list_forms",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestByteformsUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newByteformsTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "byteforms.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
