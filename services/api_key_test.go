package services

import (
	"encoding/base64"
	"errors"
	"testing"
)

func TestResolveAPIKeyInjection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		credentials string
		injection   apiKeyInjection
		headerName  string
		headerValue string
		queryName   string
		queryValue  string
	}{
		{
			name:        "bearer authorization",
			credentials: `{"apiKey":"secret"}`,
			injection:   apiKeyHeader("Authorization", "Bearer "),
			headerName:  "Authorization",
			headerValue: "Bearer secret",
		},
		{
			name:        "custom header without prefix",
			credentials: `{"apiKey":"secret"}`,
			injection:   apiKeyHeader("x-api-key", ""),
			headerName:  "x-api-key",
			headerValue: "secret",
		},
		{
			name:        "custom header with prefix",
			credentials: `{"apiKey":"secret"}`,
			injection:   apiKeyHeader("Key", "Token "),
			headerName:  "Key",
			headerValue: "Token secret",
		},
		{
			name:        "query parameter",
			credentials: `{"apiKey":"secret"}`,
			injection:   apiKeyQuery("api_key"),
			queryName:   "api_key",
			queryValue:  "secret",
		},
		{
			name:        "basic auth without suffix",
			credentials: `{"apiKey":"secret"}`,
			injection:   apiKeyBasic(""),
			headerName:  "Authorization",
			headerValue: "Basic " + base64.StdEncoding.EncodeToString([]byte("secret")),
		},
		{
			name:        "basic auth with empty password",
			credentials: `{"apiKey":"secret"}`,
			injection:   apiKeyBasic(":"),
			headerName:  "Authorization",
			headerValue: "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:")),
		},
		{
			name:        "basic auth with password",
			credentials: `{"apiKey":"secret"}`,
			injection:   apiKeyBasic(":ignored"),
			headerName:  "Authorization",
			headerValue: "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:ignored")),
		},
		{
			name:        "provider-specific fields sit beside apiKey",
			credentials: `{"apiKey":"secret","baseUrl":"https://example.test","region":"us"}`,
			injection:   apiKeyHeader("Authorization", "Bearer "),
			headerName:  "Authorization",
			headerValue: "Bearer secret",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			auth, err := resolveAPIKey(test.credentials, "Example", test.injection)
			if err != nil {
				t.Fatalf("resolveAPIKey() error = %v", err)
			}
			if auth.HeaderName != test.headerName || auth.HeaderValue != test.headerValue {
				t.Fatalf("header = %q: %q, want %q: %q", auth.HeaderName, auth.HeaderValue, test.headerName, test.headerValue)
			}
			if auth.QueryName != test.queryName || auth.QueryValue != test.queryValue {
				t.Fatalf("query = %q=%q, want %q=%q", auth.QueryName, auth.QueryValue, test.queryName, test.queryValue)
			}
		})
	}
}

func TestResolveAPIKeyCredentialErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		credentials string
	}{
		{name: "missing credential", credentials: ""},
		{name: "whitespace credential", credentials: "   "},
		{name: "non JSON", credentials: "not json"},
		{name: "missing apiKey", credentials: `{"baseUrl":"https://example.test"}`},
		{name: "blank apiKey", credentials: `{"apiKey":"  "}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := resolveAPIKey(test.credentials, "Example", apiKeyHeader("Authorization", "Bearer "))
			if err == nil {
				t.Fatal("resolveAPIKey() error = nil, want a credential error")
			}
			var runtimeError *RuntimeError
			if !errors.As(err, &runtimeError) {
				t.Fatalf("error = %v, want a RuntimeError", err)
			}
			if runtimeError.Code != ErrCredentialInvalid.Code || runtimeError.Status != ErrCredentialInvalid.Status {
				t.Fatalf("error = %s/%d, want %s/%d", runtimeError.Code, runtimeError.Status, ErrCredentialInvalid.Code, ErrCredentialInvalid.Status)
			}
		})
	}
}
