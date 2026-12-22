package providers

import (
	"encoding/base64"
	"errors"
	"testing"

	"app/services/contract"
)

func TestResolveAPIKeyInjection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		credentials string
		injection   APIKeyInjection
		headerName  string
		headerValue string
		queryName   string
		queryValue  string
		bodyName    string
		bodyValue   string
		formBody    bool
		pathValue   string
	}{
		{
			name:        "bearer authorization",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyHeader("Authorization", "Bearer "),
			headerName:  "Authorization",
			headerValue: "Bearer secret",
		},
		{
			name:        "custom header without prefix",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyHeader("x-api-key", ""),
			headerName:  "x-api-key",
			headerValue: "secret",
		},
		{
			name:        "custom header with prefix",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyHeader("Key", "Token "),
			headerName:  "Key",
			headerValue: "Token secret",
		},
		{
			name:        "query parameter",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyQuery("api_key"),
			queryName:   "api_key",
			queryValue:  "secret",
		},
		{
			name:        "basic auth without suffix",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyBasic(""),
			headerName:  "Authorization",
			headerValue: "Basic " + base64.StdEncoding.EncodeToString([]byte("secret")),
		},
		{
			name:        "basic auth with empty password",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyBasic(":"),
			headerName:  "Authorization",
			headerValue: "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:")),
		},
		{
			name:        "basic auth with password",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyBasic(":ignored"),
			headerName:  "Authorization",
			headerValue: "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:ignored")),
		},
		{
			name:        "provider-specific fields sit beside apiKey",
			credentials: `{"apiKey":"secret","baseUrl":"https://example.test","region":"us"}`,
			injection:   APIKeyHeader("Authorization", "Bearer "),
			headerName:  "Authorization",
			headerValue: "Bearer secret",
		},
		{
			name:        "json body field",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyJSONBody("apiKey"),
			bodyName:    "apiKey",
			bodyValue:   "secret",
		},
		{
			name:        "form body field",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyFormBody("api_key"),
			bodyName:    "api_key",
			bodyValue:   "secret",
			formBody:    true,
		},
		{
			name:        "url path segment",
			credentials: `{"apiKey":"secret"}`,
			injection:   APIKeyPath(),
			pathValue:   "secret",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			auth, err := ResolveAPIKey(test.credentials, "Example", test.injection)
			if err != nil {
				t.Fatalf("resolveAPIKey() error = %v", err)
			}
			if auth.HeaderName != test.headerName || auth.HeaderValue != test.headerValue {
				t.Fatalf("header = %q: %q, want %q: %q", auth.HeaderName, auth.HeaderValue, test.headerName, test.headerValue)
			}
			if auth.QueryName != test.queryName || auth.QueryValue != test.queryValue {
				t.Fatalf("query = %q=%q, want %q=%q", auth.QueryName, auth.QueryValue, test.queryName, test.queryValue)
			}
			if auth.BodyName != test.bodyName || auth.BodyValue != test.bodyValue || auth.FormBody != test.formBody {
				t.Fatalf("body = %q=%q form=%t, want %q=%q form=%t", auth.BodyName, auth.BodyValue, auth.FormBody, test.bodyName, test.bodyValue, test.formBody)
			}
			if auth.PathValue != test.pathValue {
				t.Fatalf("path = %q, want %q", auth.PathValue, test.pathValue)
			}
		})
	}
}

func TestResolveAPIKeyCredentialErrors(t *testing.T) {
	t.Parallel()

	credentials := []struct {
		name  string
		value string
	}{
		{name: "missing credential", value: ""},
		{name: "whitespace credential", value: "   "},
		{name: "non JSON", value: "not json"},
		{name: "missing apiKey", value: `{"baseUrl":"https://example.test"}`},
		{name: "blank apiKey", value: `{"apiKey":"  "}`},
	}
	injections := []struct {
		name      string
		injection APIKeyInjection
	}{
		{name: "header", injection: APIKeyHeader("Authorization", "Bearer ")},
		{name: "query", injection: APIKeyQuery("api_key")},
		{name: "json body", injection: APIKeyJSONBody("apiKey")},
		{name: "form body", injection: APIKeyFormBody("api_key")},
		{name: "path", injection: APIKeyPath()},
	}

	for _, credential := range credentials {
		for _, injection := range injections {
			t.Run(credential.name+"/"+injection.name, func(t *testing.T) {
				t.Parallel()

				_, err := ResolveAPIKey(credential.value, "Example", injection.injection)
				if err == nil {
					t.Fatal("resolveAPIKey() error = nil, want a credential error")
				}
				var runtimeError *contract.RuntimeError
				if !errors.As(err, &runtimeError) {
					t.Fatalf("error = %v, want a contract.RuntimeError", err)
				}
				if runtimeError.Code != contract.ErrCredentialInvalid.Code || runtimeError.Status != contract.ErrCredentialInvalid.Status {
					t.Fatalf("error = %s/%d, want %s/%d", runtimeError.Code, runtimeError.Status, contract.ErrCredentialInvalid.Code, contract.ErrCredentialInvalid.Status)
				}
			})
		}
	}
}

func TestAPIKeyPathURL(t *testing.T) {
	t.Parallel()

	auth, err := ResolveAPIKey(`{"apiKey":"a/b c"}`, "Example", APIKeyPath())
	if err != nil {
		t.Fatalf("resolveAPIKey() error = %v", err)
	}
	if got, want := APIKeyPathURL("https://example.test/api/json/ip/{apiKey}/8.8.8.8", auth), "https://example.test/api/json/ip/a%2Fb%20c/8.8.8.8"; got != want {
		t.Fatalf("apiKeyPathURL() = %q, want %q", got, want)
	}
}
