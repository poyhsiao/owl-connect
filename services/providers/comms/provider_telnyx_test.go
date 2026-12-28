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

const telnyxTestCredentials = `{"apiKey":"telnyx-secret"}`

func newTelnyxTestExecutor(t *testing.T, handler http.HandlerFunc) *telnyxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTelnyxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTelnyxActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "telnyx.list_messaging_profiles", input: map[string]any{"filterName": "main", "pageSize": float64(2)}, wantPath: "/messaging_profiles", wantQuery: map[string]string{"filter[name]": "main", "page[size]": "2"}},
		{action: "telnyx.retrieve_messaging_profile", input: map[string]any{"id": "mp-1"}, wantPath: "/messaging_profiles/mp-1"},
		{action: "telnyx.retrieve_message", input: map[string]any{"id": "msg-1"}, wantPath: "/messages/msg-1"},
		{action: "telnyx.send_message", input: map[string]any{"to": "+15551234567", "from": "+15557654321", "text": "hi", "messagingProfileId": "mp-1"}, wantMethod: http.MethodPost, wantPath: "/messages", wantBody: map[string]any{"to": "+15551234567", "messaging_profile_id": "mp-1", "text": "hi"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTelnyxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer telnyx-secret" {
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
				_, _ = w.Write([]byte(`{"data":{"id":"msg-1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: telnyxTestCredentials, Input: tc.input,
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

func TestTelnyxValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTelnyxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"telnyx-secret rejected"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telnyx.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telnyx.retrieve_message", Credentials: telnyxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telnyx.send_message", Credentials: telnyxTestCredentials, Input: map[string]any{"to": "+15551234567", "text": "hi"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telnyx.send_message", Credentials: telnyxTestCredentials, Input: map[string]any{"to": "+15551234567", "from": "+15557654321", "type": "MMS"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telnyx.retrieve_message", Credentials: telnyxTestCredentials, Input: map[string]any{"id": "msg-1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "telnyx-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	badCred := newTelnyxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	_, err = badCred.Execute(context.Background(), contract.ExecuteRequest{ActionID: "telnyx.list_messaging_profiles", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
