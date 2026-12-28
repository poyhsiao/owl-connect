package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appStoreConnectCredentials = `{"keyId":"KEY123","issuerId":"ISSUER123","privateKey":"` + providertest.AppleTestPrivateKey + `"}`

func newAppStoreConnectTestExecutor(t *testing.T, handler http.HandlerFunc) *appStoreConnectExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppStoreConnectExecutor()
	executor.client, executor.origin = server.Client(), server.URL
	return executor
}

func TestAppStoreConnectActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newAppStoreConnectTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimPrefix(r.Header.Get("authorization"), "Bearer ")
		parts := strings.Split(auth, ".")
		if len(parts) != 3 {
			t.Errorf("invalid auth JWT: %q", auth)
		} else {
			claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var claimMap map[string]any
			if err := json.Unmarshal(claims, &claimMap); err != nil || claimMap["iss"] != "ISSUER123" || claimMap["aud"] != "appstoreconnect-v1" {
				t.Errorf("JWT claims = %s, %v", claims, err)
			}
		}
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"data":[{"id":"app-1","type":"apps","attributes":{"name":"Demo"}}],"meta":{"total":1}}`))
	})
	ctx := context.Background()
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"app_store_connect.list_apps", map[string]any{"bundleId": "com.example.app", "limit": 5}, "/v1/apps?"},
		{"app_store_connect.get_app", map[string]any{"appId": "app-1"}, "GET /v1/apps/app-1"},
		{"app_store_connect.list_app_store_versions", map[string]any{"appId": "app-1"}, "/v1/apps/app-1/appStoreVersions"},
		{"app_store_connect.list_builds", map[string]any{"appId": "app-1"}, "/v1/builds?"},
		{"app_store_connect.list_customer_reviews", map[string]any{"appId": "app-1"}, "/v1/apps/app-1/customerReviews"},
		{"app_store_connect.list_beta_groups", map[string]any{"appId": "app-1"}, "/v1/betaGroups?"},
		{"app_store_connect.list_users", map[string]any{"username": "alice"}, "/v1/users?"},
		{"app_store_connect.create_review_submission", map[string]any{"appId": "app-1"}, "POST /v1/reviewSubmissions"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: appStoreConnectCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)["data"]; !ok {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if !strings.Contains(seen[len(seen)-1], tc.want) {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
}

func TestAppStoreConnectErrors(t *testing.T) {
	t.Parallel()
	var seenJWT string
	executor := newAppStoreConnectTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seenJWT = strings.TrimPrefix(r.Header.Get("authorization"), "Bearer ")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"title":"Unauthorized","detail":"` + seenJWT + `"}]}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "app_store_connect.list_apps", Credentials: appStoreConnectCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if seenJWT == "" || strings.Contains(err.Error(), seenJWT) || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "app_store_connect.list_apps", nil, contract.ErrCredentialInvalid.Code},
		{`{"keyId":"K","privateKey":"bad"}`, "app_store_connect.list_apps", nil, contract.ErrCredentialInvalid.Code},
		{appStoreConnectCredentials, "app_store_connect.get_app", map[string]any{}, contract.ErrInvalidInput.Code},
		{appStoreConnectCredentials, "app_store_connect.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
