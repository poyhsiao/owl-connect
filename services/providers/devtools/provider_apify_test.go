package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apifyTestCredentials = `{"apiKey":"test-key"}`

func newApifyTestExecutor(t *testing.T, handler http.HandlerFunc) *apifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestApifyGetCurrentUser(t *testing.T) {
	t.Parallel()

	var method, path, authorization string
	executor := newApifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization = r.Method, r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":{"id":"user-1","username":"apify-user"}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apify.get_current_user",
		Credentials: apifyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if method != http.MethodGet || path != "/v2/users/me" || authorization != "Bearer test-key" {
		t.Fatalf("request = %s %s %q", method, path, authorization)
	}
	user := out.(map[string]any)["user"].(map[string]any)
	if user["id"] != "user-1" || user["username"] != "apify-user" {
		t.Fatalf("user = %#v", user)
	}
}

func TestApifyRunActor(t *testing.T) {
	t.Parallel()

	var path string
	var query map[string][]string
	var body map[string]any
	executor := newApifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.EscapedPath(), r.URL.Query()
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"data":{"id":"run-1","status":"READY"}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "apify.run_actor",
		Input: map[string]any{
			"actorId":      "apify/web-scraper",
			"input":        map[string]any{"startUrls": []any{"https://example.com"}},
			"memoryMbytes": float64(512),
			"timeoutSecs":  float64(60),
			"build":        "latest",
		},
		Credentials: apifyTestCredentials,
	})
	if err != nil {
		t.Fatalf("run_actor: %v", err)
	}
	if path != "/v2/acts/apify%2Fweb-scraper/runs" {
		t.Fatalf("path = %q", path)
	}
	if query["memory"][0] != "512" || query["timeout"][0] != "60" || query["build"][0] != "latest" {
		t.Fatalf("query = %#v", query)
	}
	if body["startUrls"] == nil {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["run"].(map[string]any)["status"] != "READY" {
		t.Fatalf("out = %#v", out)
	}
}

func TestApifyInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newApifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apify.get_actor",
		Credentials: apifyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestApifyUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newApifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apify.get_current_user",
		Credentials: apifyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestApifyCredentialError(t *testing.T) {
	t.Parallel()

	executor := newApifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "apify.get_current_user"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestApifyNonObjectResponse(t *testing.T) {
	t.Parallel()

	executor := newApifyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "apify.get_current_user", Credentials: apifyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
