package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pendoTestCredentials = `{"apiKey":"pendosecret"}`

func newPendoTestExecutor(t *testing.T, handler http.HandlerFunc) *pendoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPendoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPendoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		wantVal  string
	}{
		{"identify", "pendo.identify", nil, "/api/v1/token/verify", "", ""},
		{"list pages", "pendo.list_pages", map[string]any{"appId": "a1", "expandAllApps": true}, "/api/v1/page", "expand", "*"},
		{"get pages", "pendo.get_pages", map[string]any{"ids": []any{"p1", "p2"}}, "/api/v1/page", "id", "p1,p2"},
		{"list features", "pendo.list_features", map[string]any{"appId": "a1"}, "/api/v1/feature", "appId", "a1"},
		{"get features", "pendo.get_features", map[string]any{"ids": []any{"f1"}}, "/api/v1/feature", "id", "f1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPendoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if r.Header.Get("x-pendo-integration-key") != "pendosecret" {
					t.Errorf("key = %q", r.Header.Get("x-pendo-integration-key"))
				}
				if tc.wantKey != "" && r.URL.Query().Get(tc.wantKey) != tc.wantVal {
					t.Errorf("query = %s, want %s=%s", r.URL.RawQuery, tc.wantKey, tc.wantVal)
				}
				if tc.name == "identify" {
					_, _ = w.Write([]byte(`{"canWrite":true}`))
					return
				}
				if tc.name == "list pages" || tc.name == "get pages" {
					_, _ = w.Write([]byte(`[{"id":"p1"}]`))
					return
				}
				_, _ = w.Write([]byte(`[{"id":"f1"}]`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pendoTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if tc.name == "identify" && result.(map[string]any)["canWrite"] != true {
				t.Fatalf("identify = %v", result)
			}
		})
	}
}

func TestPendoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPendoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad pendosecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pendo.identify", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pendo.identify", Credentials: `{"apiKey":"pendosecret","region":"mars"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pendo.get_pages", Credentials: pendoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pendo.unknown", Credentials: pendoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pendo.identify", Credentials: pendoTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pendosecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPendoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pendo.identify", Credentials: pendoTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
