package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const planetScaleTestCredentials = `{"apiKey":"planetscale-secret","serviceTokenId":"tok1"}`

func newPlanetScaleTestExecutor(t *testing.T, handler http.HandlerFunc) *planetScaleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlanetScaleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlanetScaleActions(t *testing.T) {
	t.Parallel()
	base := map[string]any{"organization": "acme", "database": "shop"}
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "planetscale.list_organizations", wantPath: "/organizations",
			response: `{"data":[{"id":"o1"}]}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["data"].([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{action: "planetscale.get_organization", input: map[string]any{"organization": "acme"}, wantPath: "/organizations/acme", response: `{"id":"o1"}`},
		{action: "planetscale.list_databases", input: map[string]any{"organization": "acme", "query": "shop"}, wantPath: "/organizations/acme/databases", response: `{"data":[]}`},
		{action: "planetscale.get_database", input: base, wantPath: "/organizations/acme/databases/shop", response: `{"name":"shop"}`},
		{
			action: "planetscale.create_database", input: map[string]any{"organization": "acme", "name": "shop", "clusterSize": "PS_10"},
			wantMethod: http.MethodPost, wantPath: "/organizations/acme/databases", response: `{"name":"shop"}`,
		},
		{
			action: "planetscale.delete_database", input: base,
			wantMethod: http.MethodDelete, wantPath: "/organizations/acme/databases/shop", response: ``,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["deleted"] != true {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{action: "planetscale.list_branches", input: base, wantPath: "/organizations/acme/databases/shop/branches", response: `{"data":[]}`},
		{action: "planetscale.get_branch", input: map[string]any{"organization": "acme", "database": "shop", "branch": "main"}, wantPath: "/organizations/acme/databases/shop/branches/main", response: `{"name":"main"}`},
		{
			action: "planetscale.create_branch", input: map[string]any{"organization": "acme", "database": "shop", "name": "dev"},
			wantMethod: http.MethodPost, wantPath: "/organizations/acme/databases/shop/branches", response: `{"name":"dev"}`,
		},
		{
			action: "planetscale.delete_branch", input: map[string]any{"organization": "acme", "database": "shop", "branch": "dev"},
			wantMethod: http.MethodDelete, wantPath: "/organizations/acme/databases/shop/branches/dev", response: ``,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPlanetScaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath || r.Header.Get("authorization") != "tok1:planetscale-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: planetScaleTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPlanetScaleErrors(t *testing.T) {
	t.Parallel()
	executor := newPlanetScaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad planetscale-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planetscale.list_organizations", Credentials: planetScaleTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "planetscale-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "planetscale.list_organizations"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planetscale.get_database", Credentials: planetScaleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planetscale.unknown", Credentials: planetScaleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
