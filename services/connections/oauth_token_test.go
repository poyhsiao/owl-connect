package connections

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"app/services/contract"
)

func TestOAuthEndpointRequestKeepsEmptyClientSecretField(t *testing.T) {
	var gotForm url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(body))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "client_secret_post"}
	status, _, err := doOAuthEndpointRequest(context.Background(), server.URL, auth, "client-id", "", map[string]string{}, false, time.Second, 1024)
	if err != nil || status != http.StatusOK {
		t.Fatalf("status = %d, err = %v", status, err)
	}
	if !gotForm.Has("client_secret") || gotForm.Get("client_secret") != "" {
		t.Fatalf("form = %v, want empty client_secret field", gotForm)
	}
}

func TestAuthorizationCodeTokenFieldsForwardCallbackParameters(t *testing.T) {
	auth := &contract.OAuth2AuthDefinition{
		TokenRequestFields: &contract.OAuthTokenRequestFields{
			GrantType: &contract.OAuthFieldName{Name: "grant", Set: true},
			Code:      &contract.OAuthFieldName{Name: "auth_code", Set: true},
			AuthorizationCode: &contract.OAuthAuthorizationCodeFields{
				GrantType: &contract.OAuthFieldName{Disabled: true, Set: true},
				State:     &contract.OAuthFieldName{Name: "oauth_state", Set: true},
			},
		},
	}

	fields := authorizationCodeTokenFields(auth, "the-code", "https://app.example/oauth/callback", "the-state", "the-verifier", map[string]string{"employer": "acme"})

	if fields["auth_code"] != "the-code" || fields["oauth_state"] != "the-state" ||
		fields["redirect_uri"] != "https://app.example/oauth/callback" ||
		fields["code_verifier"] != "the-verifier" || fields["employer"] != "acme" {
		t.Fatalf("fields = %v", fields)
	}
	if _, exists := fields["grant"]; exists {
		t.Fatalf("suppressed nested grant_type was included: %v", fields)
	}
	if _, exists := fields["grant_type"]; exists {
		t.Fatalf("default grant_type was included: %v", fields)
	}
}
