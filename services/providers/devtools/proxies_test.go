package devtools

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestAlgoliaProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":"key"}`, `{"apiKey":"key","applicationId":"bad app!"}`} {
		_, err := NewAlgoliaProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/1/indexes", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAmplitudeProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	if amplitudeBaseURL("eu") != amplitudeEUAPIBaseURL || amplitudeBaseURL("default") != amplitudeAPIBaseURL {
		t.Fatalf("residency base URLs = %q, %q", amplitudeBaseURL("eu"), amplitudeBaseURL("default"))
	}
	for _, credentials := range []string{"", `{"apiKey":"key"}`, `{"apiKey":"key","apiKeyId":"id","dataResidency":"mars"}`} {
		_, err := NewAmplitudeProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/1/events", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAnchorBrowserProxyAuthorizesAPIKey(t *testing.T) {
	t.Parallel()

	proxy := NewAnchorBrowserProxy()
	if name, value := proxy.forward.Authorize("secret"); name != "anchor-api-key" || value != "secret" {
		t.Fatalf("authorize = %s %q", name, value)
	}
	_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/v1/sessions", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestAnyapiProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json"} {
		_, err := NewAnyapiProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/v1/run", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAnydbProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":"key"}`} {
		_, err := NewAnydbProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/v1/records", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
