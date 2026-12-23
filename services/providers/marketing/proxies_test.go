package marketing

import (
	"testing"
)

func TestAmbivoProxyAuthorization(t *testing.T) {
	t.Parallel()

	if header := ambivoAuthorizationHeader("token"); header != "Bearer token" {
		t.Fatalf("authorization = %q", header)
	}
	if header := ambivoAuthorizationHeader("Bearer token"); header != "Bearer token" {
		t.Fatalf("authorization = %q", header)
	}

	proxy := NewAmbivoProxy()
	if header := proxy.forward.Headers("token")["Authorization"]; header != "Bearer token" {
		t.Fatalf("proxy authorization = %q", header)
	}
}

func TestAmplemarketProxyAuthorizesBearer(t *testing.T) {
	t.Parallel()

	proxy := NewAmplemarketProxy()
	if name, value := proxy.forward.Authorize("secret"); name != "Authorization" || value != "Bearer secret" {
		t.Fatalf("authorize = %s %q", name, value)
	}
}
