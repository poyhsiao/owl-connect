package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const truveraTestCredentials = `{"apiKey":"truvera-secret"}`

func newTruveraTestExecutor(t *testing.T, handler http.HandlerFunc) *truveraExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTruveraExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTruveraActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		array    bool
	}{
		{"truvera.get_profile", nil, http.MethodGet, "/data/profile", false},
		{"truvera.list_dids", map[string]any{"limit": 10}, http.MethodGet, "/dids", true},
		{"truvera.get_did", map[string]any{"did": "did:example:1"}, http.MethodGet, "/dids/did:example:1", false},
		{"truvera.create_did", map[string]any{"type": "indy"}, http.MethodPost, "/dids", false},
		{"truvera.delete_did", map[string]any{"did": "did:example:1"}, http.MethodDelete, "/dids/did:example:1", false},
		{"truvera.list_credential_schemas", nil, http.MethodGet, "/schemas", true},
		{"truvera.get_credential_schema", map[string]any{"schemaId": "s1"}, http.MethodGet, "/schemas/s1", false},
		{"truvera.create_credential_schema", map[string]any{"schema": map[string]any{"name": "degree"}}, http.MethodPost, "/schemas", false},
		{"truvera.delete_credential_schema", map[string]any{"schemaId": "s1"}, http.MethodDelete, "/schemas/s1", false},
		{"truvera.get_job", map[string]any{"jobId": "j1"}, http.MethodGet, "/jobs/j1", false},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTruveraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer truvera-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "truvera.create_credential_schema" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["name"] != "degree" {
						t.Errorf("body = %v, %v", body, err)
					}
				}
				if tc.array {
					_, _ = w.Write([]byte(`[{"id":"1"}]`))
					return
				}
				switch tc.action {
				case "truvera.get_profile":
					_, _ = w.Write([]byte(`{"name":"Alice","image":"img.png"}`))
				case "truvera.create_did", "truvera.delete_did", "truvera.create_credential_schema", "truvera.delete_credential_schema":
					_, _ = w.Write([]byte(`{"id":"j1","data":{}}`))
				case "truvera.get_job":
					_, _ = w.Write([]byte(`{"id":"j1","status":"completed","result":{}}`))
				default:
					_, _ = w.Write([]byte(`{"id":"1","did":"did:example:1","name":"degree"}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: truveraTestCredentials, Input: tc.input,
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

func TestTruveraValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTruveraTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"truvera-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "truvera.get_profile", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "truvera.get_profile", Credentials: `{"apiKey":"truvera-secret","apiBaseUrl":"https://evil.example.com"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "truvera.get_did", Credentials: truveraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "truvera.get_profile", Credentials: truveraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "truvera-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "truvera.unknown", Credentials: truveraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
