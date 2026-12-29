package connections

import (
	"context"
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		body := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(body)
		gotForm, _ = url.ParseQuery(string(body))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	app := &models.OAuthApp{ClientID: "client-id"}
	app.SetSecret("client-secret")
	auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "client_secret_basic"}
	err := requestOAuthTokenRevocation(context.Background(), auth, app, server.URL, "refresh-token", "refresh_token")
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
	err := requestOAuthTokenRevocation(ctx, auth, nil, server.URL, "refresh-token", "refresh_token")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want timeout", err)
	}
}
