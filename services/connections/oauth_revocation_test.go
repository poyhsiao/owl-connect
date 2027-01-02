package connections

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func TestOAuthRevocationUsesBasicAuthHeader(t *testing.T) {
	var gotAuthorization, gotContentType string
	var gotForm url.Values
	endpoint := oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(body))
		w.WriteHeader(http.StatusOK)
	})})

	app := oauthTestApp("client-secret")
	auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "client_secret_basic"}
	err := endpoint.Revoke(context.Background(), auth, app, "https://provider.example/revoke", "refresh-token", "refresh_token", oauthRevocationTimeout)
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if !strings.HasPrefix(gotContentType, "application/x-www-form-urlencoded") {
		t.Fatalf("content-type = %q", gotContentType)
	}
	if gotAuthorization != "Basic Y2xpZW50LWlkOmNsaWVudC1zZWNyZXQ=" {
		t.Fatalf("authorization = %q", gotAuthorization)
	}
	if gotForm.Get("token") != "refresh-token" || gotForm.Get("token_type_hint") != "refresh_token" {
		t.Fatalf("form = %v", gotForm)
	}
	if gotForm.Has("client_id") || gotForm.Has("client_secret") {
		t.Fatalf("basic auth repeated client credentials in body: %v", gotForm)
	}
}

func TestOAuthRevocationOmitsClientIDWhenAppHasNone(t *testing.T) {
	var gotForm url.Values
	endpoint := oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(body))
		w.WriteHeader(http.StatusOK)
	})})

	auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "client_secret_post"}
	err := endpoint.Revoke(context.Background(), auth, &models.OAuthApp{}, "https://provider.example/revoke", "refresh-token", "refresh_token", oauthRevocationTimeout)
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if gotForm.Has("client_id") || gotForm.Has("client_secret") {
		t.Fatalf("form = %v, want no client credentials", gotForm)
	}
}

func TestOAuthRevocationTimesOut(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "none"}
	endpoint := oauthTestEndpoint(liveOAuthHTTPAdapter{})
	err := endpoint.Revoke(ctx, auth, nil, server.URL, "refresh-token", "refresh_token", oauthRevocationTimeout)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want timeout", err)
	}
}
