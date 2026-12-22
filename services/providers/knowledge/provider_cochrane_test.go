package knowledge

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestCochraneRequests(t *testing.T) {
	t.Parallel()
	var method, path, accept, authorization string
	response := `{"title":"review"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		accept, authorization = r.Header.Get("accept"), r.Header.Get("authorization")
		_, _ = io.WriteString(w, response)
	})
	executor := &cochraneExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"authMethod":"basic","username":"user","password":"pass"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cochrane.get_review_metadata",
		Input:       map[string]any{"reviewId": "CD123"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("metadata: %v", err)
	}
	if method != http.MethodGet || path != "/rest/reviews/CD123/metadata" || accept != "application/json" {
		t.Fatalf("request = %s %s accept=%q", method, path, accept)
	}
	if authorization != "Basic dXNlcjpwYXNz" {
		t.Fatalf("authorization = %q", authorization)
	}
	if metadata, _ := out.(map[string]any)["metadata"].(map[string]any); metadata["title"] != "review" {
		t.Fatalf("out = %#v", out)
	}

	response = `[{"language":"es"},{"language":"fr"}]`
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cochrane.list_review_translations",
		Input:       map[string]any{"reviewId": "CD123", "version": "7.0"},
		Credentials: `{"authMethod":"bearer","bearerToken":"token"}`,
	})
	if err != nil {
		t.Fatalf("translations: %v", err)
	}
	if path != "/rest/reviews/CD123/7.0/translations" || authorization != "Bearer token" {
		t.Fatalf("request = %s authorization=%q", path, authorization)
	}
	if translations, _ := out.(map[string]any)["translations"].([]any); len(translations) != 2 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"not":"an array"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cochrane.list_review_translations",
		Input:       map[string]any{"reviewId": "CD123"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestCochraneIdentityAndErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var path, query, accept string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, query, accept = r.URL.Path, r.URL.RawQuery, r.Header.Get("accept")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `<xml/>`)
	})
	executor := &cochraneExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"authMethod":"basic","username":"user","password":"pass"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	if path != "/rest/reviews" || query != "myRole=Author&published=false" || accept != "application/xml;charset=utf-8" {
		t.Fatalf("request = %s?%s accept=%q", path, query, accept)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cochrane.get_review_roles",
		Input:       map[string]any{"reviewId": "CD123"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestCochraneValidatesCredential(t *testing.T) {
	t.Parallel()
	executor := NewCochraneExecutor()
	tests := []struct {
		name        string
		credentials string
	}{
		{name: "unknown method", credentials: `{"authMethod":"token"}`},
		{name: "bearer without token", credentials: `{"authMethod":"bearer"}`},
		{name: "basic without password", credentials: `{"authMethod":"basic","username":"user"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "cochrane.get_review_metadata",
				Input:       map[string]any{"reviewId": "CD123"},
				Credentials: tt.credentials,
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		})
	}
}
