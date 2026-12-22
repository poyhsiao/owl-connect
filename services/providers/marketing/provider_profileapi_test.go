package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const profileapiTestCredentials = `{"apiKey":"secret"}`

func newProfileAPITestExecutor(t *testing.T, handler http.HandlerFunc) *ProfileAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &ProfileAPIExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestProfileAPIReverseLookups(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action string
		path   string
		field  string
		value  string
	}{
		{"profileapi.reverse_lookup_email", "/2024-03-01/email-contacts/reverse-lookup", "email", "person@example.com"},
		{"profileapi.reverse_lookup_phone", "/2024-03-01/phone-contacts/reverse-lookup", "phone", "+14155551234"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newProfileAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "ApiKey secret" {
					t.Errorf("Authorization = %q, want %q", got, "ApiKey secret")
				}
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &request)
				_, _ = io.WriteString(w, `{"data":{"id":"abc123","linkedInUrl":"https://linkedin.test/in/person"}}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: profileapiTestCredentials,
				Input:       map[string]any{test.field: "  " + test.value + "  "},
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if request[test.field] != test.value {
				t.Errorf("request = %#v", request)
			}
			data := out.(map[string]any)["data"].(map[string]any)
			if data["id"] != "abc123" {
				t.Errorf("data = %#v", data)
			}
		})
	}
}

func TestProfileAPIErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnprocessableEntity, `{"error":"bad email"}`, "provider_error", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newProfileAPITestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "profileapi.reverse_lookup_email",
				Credentials: profileapiTestCredentials,
				Input:       map[string]any{"email": "person@example.com"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestProfileAPIInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newProfileAPITestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"profileapi.reverse_lookup_email", map[string]any{}},
		{"profileapi.reverse_lookup_phone", map[string]any{"phone": "4155551234"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: profileapiTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "profileapi.reverse_lookup_email",
			Credentials: credentials,
			Input:       map[string]any{"email": "person@example.com"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestProfileAPIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newProfileAPITestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "profileapi.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
