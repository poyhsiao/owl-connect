package devtools

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appcircleTestCredentials = `{"apiKey":"secret","apiKeyName":"my-key"}`

func newAppcircleTestExecutor(t *testing.T, handler http.HandlerFunc) *appcircleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppcircleExecutor()
	executor.client, executor.baseURL, executor.authURL = server.Client(), server.URL, server.URL+"/auth/token"

	return executor
}

func TestAppcircleListOrganizations(t *testing.T) {
	t.Parallel()

	var form url.Values
	var authorization, query string
	executor := newAppcircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/token":
			_ = r.ParseForm()
			form = r.PostForm
			_, _ = w.Write([]byte(`{"access_token":"token-1"}`))
		case "/identity/v1/organizations":
			authorization, query = r.Header.Get("Authorization"), r.URL.Query().Get("perPage")
			_, _ = w.Write([]byte(`{"data":[{"id":"org-1","name":"Acme"}],"page":1,"perPage":10,"total":1}`))
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appcircle.list_organizations",
		Input:       map[string]any{"page": float64(1), "perPage": float64(10)},
		Credentials: appcircleTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_organizations: %v", err)
	}
	if form.Get("name") != "my-key" || form.Get("secret") != "secret" {
		t.Fatalf("form = %#v", form)
	}
	if authorization != "Bearer token-1" || query != "10" {
		t.Fatalf("request = %q %q", authorization, query)
	}
	payload := out.(map[string]any)
	organizations := payload["organizations"].([]map[string]any)
	if len(organizations) != 1 || organizations[0]["name"] != "Acme" {
		t.Fatalf("organizations = %#v", organizations)
	}
	if payload["perPage"] != int64(10) {
		t.Fatalf("perPage = %#v", payload["perPage"])
	}
}

func TestAppcircleListBuildProfiles(t *testing.T) {
	t.Parallel()

	executor := newAppcircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"token-1"}`))
			return
		}
		if r.URL.Query().Get("Page") != "2" || r.URL.Query().Get("Size") != "5" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"profile-1","name":"iOS"}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appcircle.list_build_profiles",
		Input:       map[string]any{"page": float64(2), "size": float64(5)},
		Credentials: appcircleTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_build_profiles: %v", err)
	}
	profiles := out.(map[string]any)["profiles"].([]map[string]any)
	if len(profiles) != 1 || profiles[0]["id"] != "profile-1" {
		t.Fatalf("profiles = %#v", profiles)
	}
}

func TestAppcircleInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAppcircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"token-1"}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"page must be positive"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appcircle.list_organizations",
		Credentials: appcircleTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestAppcircleUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAppcircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"token-1"}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appcircle.list_organizations",
		Credentials: appcircleTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAppcircleCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAppcircleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, credentials := range []string{"", `{"apiKey":"secret"}`, `not-json`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "appcircle.list_organizations",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
