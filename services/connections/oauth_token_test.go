package connections

import (
	"testing"

	"app/services/contract"
)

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
