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

const paradymTestCredentials = `{"apiKey":"paradym-secret"}`

func newParadymTestExecutor(t *testing.T, handler http.HandlerFunc) *paradymExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewParadymExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestParadymActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
		wantKey    string
	}{
		{action: "paradym.list_projects", wantPath: "/v1/projects", wantKey: "projects"},
		{action: "paradym.create_openid4vc_credential_offer", input: map[string]any{"projectId": "P1", "credentials": []any{"c"}}, wantMethod: http.MethodPost, wantPath: "/v1/projects/P1/openid4vc/issuance/offer", wantBody: map[string]any{"credentials": []any{"c"}}, wantKey: "offer"},
		{action: "paradym.get_openid4vc_issuance_session", input: map[string]any{"projectId": "P1", "openId4VcIssuanceId": "ISS1"}, wantPath: "/v1/projects/P1/openid4vc/issuance/ISS1", wantKey: "issuance"},
		{action: "paradym.list_openid4vc_issuance_sessions", input: map[string]any{"projectId": "P1", "filterStatus": "active"}, wantPath: "/v1/projects/P1/openid4vc/issuance", wantQuery: "filter%5Bstatus%5D=active", wantKey: "issuances"},
		{action: "paradym.create_openid4vc_verification_request", input: map[string]any{"projectId": "P1", "presentationTemplateId": "TPL1"}, wantMethod: http.MethodPost, wantPath: "/v1/projects/P1/openid4vc/verification/request", wantKey: "verification"},
		{action: "paradym.get_openid4vc_verification_session", input: map[string]any{"projectId": "P1", "openId4VcVerificationId": "VER1"}, wantPath: "/v1/projects/P1/openid4vc/verification/VER1", wantKey: "verification"},
		{action: "paradym.list_openid4vc_verification_sessions", input: map[string]any{"projectId": "P1"}, wantPath: "/v1/projects/P1/openid4vc/verification", wantKey: "verifications"},
		{action: "paradym.list_sd_jwt_vc_credential_templates", input: map[string]any{"projectId": "P1", "searchName": "ID"}, wantPath: "/v1/projects/P1/templates/credentials/sd-jwt-vc", wantQuery: "search%5Bname%5D=ID", wantKey: "templates"},
		{action: "paradym.list_mdoc_credential_templates", input: map[string]any{"projectId": "P1"}, wantPath: "/v1/projects/P1/templates/credentials/mdoc", wantKey: "templates"},
		{action: "paradym.list_presentation_templates", input: map[string]any{"projectId": "P1"}, wantPath: "/v1/projects/P1/templates/presentations", wantKey: "templates"},
		{action: "paradym.list_issued_credentials", input: map[string]any{"projectId": "P1", "pageSize": 5}, wantPath: "/v1/projects/P1/issuance", wantQuery: "page%5Bsize%5D=5", wantKey: "credentials"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newParadymTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("X-Access-Token"); got != "paradym-secret" {
					t.Errorf("token = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						got, ok := body[key]
						if !ok {
							t.Errorf("body[%s] missing: %v", key, body)
							continue
						}
						if key == "credentials" {
							if items, ok := got.([]any); !ok || len(items) != len(want.([]any)) {
								t.Errorf("credentials = %v", got)
							}
						} else if got != want {
							t.Errorf("body[%s] = %v, want %v", key, got, want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"data":{"projects":[],"issuances":[],"verifications":[],"templates":[],"credentials":[],"id":"1"},"meta":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: paradymTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %q", out, tc.wantKey)
			}
		})
	}
}

func TestParadymValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newParadymTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"paradym-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paradym.list_projects", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paradym.list_issued_credentials", Credentials: paradymTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paradym.get_openid4vc_issuance_session", Credentials: paradymTestCredentials, Input: map[string]any{"projectId": "P1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paradym.list_projects", Credentials: paradymTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "paradym-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paradym.unknown", Credentials: paradymTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newParadymTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paradym.list_projects", Credentials: paradymTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
