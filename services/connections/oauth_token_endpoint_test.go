package connections

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/services/contract"
)

func oauthTestEndpoint(adapter oauthHTTPAdapter) *oauthTokenEndpoint {
	endpoint := newOAuthTokenEndpoint(adapter)
	endpoint.now = func(context.Context) time.Time { return time.Unix(1_800_000_000, 0) }

	return endpoint
}

type recordedOAuthRequest struct {
	Method        string
	Path          string
	ContentType   string
	Authorization string
	Body          []byte
}

func oauthTestHandler(record *recordedOAuthRequest, status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		*record = recordedOAuthRequest{
			Method:        r.Method,
			Path:          r.URL.Path,
			ContentType:   r.Header.Get("Content-Type"),
			Authorization: r.Header.Get("Authorization"),
			Body:          payload,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

func oauthTestApp(secret string) *models.OAuthApp {
	app := &models.OAuthApp{ClientID: "client-id"}
	app.SetSecret(secret)
	return app
}

func oauthTestRequestBody(t *testing.T, record recordedOAuthRequest, jsonBody bool) map[string]string {
	t.Helper()
	fields := map[string]string{}
	if jsonBody {
		if err := json.Unmarshal(record.Body, &fields); err != nil {
			t.Fatalf("decode json body %q: %v", record.Body, err)
		}
		return fields
	}
	values, err := url.ParseQuery(string(record.Body))
	if err != nil {
		t.Fatalf("parse form body %q: %v", record.Body, err)
	}
	for key, list := range values {
		if len(list) > 0 {
			fields[key] = list[0]
		}
	}
	return fields
}

func TestOAuthTokenEndpointClientAuthMatrix(t *testing.T) {
	const tokenResponse = `{"access_token":"access-token","refresh_token":"refresh-token","token_type":"Bearer","expires_in":3600,"scope":"read write"}`
	mappedFields := &contract.OAuthTokenRequestFields{
		GrantType:    &contract.OAuthFieldName{Name: "grant", Set: true},
		Code:         &contract.OAuthFieldName{Name: "auth_code", Set: true},
		RedirectURI:  &contract.OAuthFieldName{Name: "callback", Set: true},
		ClientID:     &contract.OAuthFieldName{Name: "app_id", Set: true},
		ClientSecret: &contract.OAuthFieldName{Name: "app_secret", Set: true},
		AuthorizationCode: &contract.OAuthAuthorizationCodeFields{
			State: &contract.OAuthFieldName{Name: "oauth_state", Set: true},
		},
		Refresh: &contract.OAuthRefreshTokenRequestFields{
			RefreshToken: &contract.OAuthFieldName{Name: "refresh", Set: true},
		},
	}
	basicHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("client%2Bid:secret%3Avalue"))

	cases := []struct {
		name          string
		method        string
		format        string
		fields        *contract.OAuthTokenRequestFields
		exchange      bool
		wantAuth      string
		wantFields    map[string]string
		forbidden     []string
		wantJSON      bool
		basicClientID bool
	}{
		{
			name:     "basic form authorization code",
			method:   "client_secret_basic",
			exchange: true,
			wantAuth: basicHeader,
			wantFields: map[string]string{
				"grant_type": "authorization_code", "code": "the-code",
				"redirect_uri": "https://app.example/callback", "code_verifier": "the-verifier",
				"employer": "acme",
			},
			forbidden: []string{"client_id", "client_secret"},
		},
		{
			name:     "post form authorization code",
			method:   "client_secret_post",
			exchange: true,
			wantFields: map[string]string{
				"grant_type": "authorization_code", "code": "the-code",
				"redirect_uri": "https://app.example/callback", "code_verifier": "the-verifier",
				"client_id": "client+id", "client_secret": "secret:value", "employer": "acme",
			},
		},
		{
			name:     "none form authorization code",
			method:   "none",
			exchange: true,
			wantFields: map[string]string{
				"grant_type": "authorization_code", "code": "the-code",
				"redirect_uri": "https://app.example/callback", "code_verifier": "the-verifier",
				"client_id": "client+id", "employer": "acme",
			},
			forbidden: []string{"client_secret"},
		},
		{
			name:     "basic json refresh with mapped fields",
			method:   "client_secret_basic",
			format:   "json",
			fields:   mappedFields,
			wantAuth: basicHeader,
			wantJSON: true,
			wantFields: map[string]string{
				"grant": "refresh_token", "refresh": "old-refresh", "app_id": "client+id",
			},
			forbidden: []string{"app_secret", "client_id", "client_secret", "grant_type", "refresh_token"},
		},
		{
			name:     "post json refresh with mapped credentials",
			method:   "client_secret_post",
			format:   "json",
			fields:   mappedFields,
			wantJSON: true,
			wantFields: map[string]string{
				"grant": "refresh_token", "refresh": "old-refresh",
				"app_id": "client+id", "app_secret": "secret:value",
			},
			forbidden: []string{"client_id", "client_secret"},
		},
		{
			name:       "none json refresh with suppressed client id",
			method:     "none",
			format:     "json",
			fields:     &contract.OAuthTokenRequestFields{ClientID: &contract.OAuthFieldName{Disabled: true, Set: true}},
			wantJSON:   true,
			wantFields: map[string]string{"grant_type": "refresh_token", "refresh_token": "old-refresh"},
			forbidden:  []string{"client_id", "client_secret"},
		},
		{
			name:          "basic with explicit client id field",
			method:        "client_secret_basic",
			fields:        &contract.OAuthTokenRequestFields{ClientID: &contract.OAuthFieldName{Name: "app_id", Set: true}},
			basicClientID: true,
			wantAuth:      basicHeader,
			wantFields:    map[string]string{"grant_type": "refresh_token", "refresh_token": "old-refresh", "app_id": "client+id"},
			forbidden:     []string{"client_id", "client_secret"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var recorded recordedOAuthRequest
			endpoint := oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: oauthTestHandler(&recorded, http.StatusOK, tokenResponse)})
			auth := &contract.OAuth2AuthDefinition{
				TokenEndpointAuthMethod: tc.method,
				TokenRequestFormat:      tc.format,
				TokenRequestFields:      tc.fields,
			}
			app := oauthTestApp("secret:value")
			app.ClientID = "client+id"

			var result *OAuthTokenResult
			var err error
			if tc.exchange {
				result, err = endpoint.ExchangeCode(context.Background(), auth, app, "https://provider.example/token",
					"the-code", "https://app.example/callback", "the-state", "the-verifier", map[string]string{"employer": "acme"}, time.Second)
			} else {
				result, err = endpoint.Refresh(context.Background(), auth, app, "https://provider.example/token",
					"old-refresh", "", nil, time.Second)
			}
			if err != nil {
				t.Fatalf("token request: %v", err)
			}
			if result.AccessToken != "access-token" || result.RefreshToken != "refresh-token" {
				t.Fatalf("result = %+v", result)
			}
			if recorded.Method != http.MethodPost || recorded.Path != "/token" {
				t.Fatalf("request = %+v", recorded)
			}
			if recorded.Authorization != tc.wantAuth {
				t.Fatalf("authorization = %q, want %q", recorded.Authorization, tc.wantAuth)
			}
			wantContentType := "application/x-www-form-urlencoded"
			if tc.wantJSON {
				wantContentType = "application/json"
			}
			if !strings.HasPrefix(recorded.ContentType, wantContentType) {
				t.Fatalf("content-type = %q, want %q", recorded.ContentType, wantContentType)
			}
			got := oauthTestRequestBody(t, recorded, tc.wantJSON)
			for key, want := range tc.wantFields {
				if got[key] != want {
					t.Fatalf("field %q = %q, want %q (body %v)", key, got[key], want, got)
				}
			}
			for _, key := range tc.forbidden {
				if _, exists := got[key]; exists {
					t.Fatalf("forbidden field %q present in body %v", key, got)
				}
			}
		})
	}
}

func TestOAuthTokenEndpointPostKeepsEmptyClientSecret(t *testing.T) {
	var recorded recordedOAuthRequest
	endpoint := oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: oauthTestHandler(&recorded, http.StatusOK, `{"access_token":"access-token"}`)})
	auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "client_secret_post"}
	_, err := endpoint.Refresh(context.Background(), auth, oauthTestApp(""), "https://provider.example/token",
		"old-refresh", "", nil, time.Second)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	fields := oauthTestRequestBody(t, recorded, false)
	if secret, exists := fields["client_secret"]; !exists || secret != "" {
		t.Fatalf("fields = %v, want empty client_secret field", fields)
	}
}

func TestOAuthTokenEndpointMappedAuthorizationCodeFields(t *testing.T) {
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

func TestOAuthTokenEndpointNeverFollowsRedirects(t *testing.T) {
	var redirected int
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(redirectTarget.Close)

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget.URL, http.StatusFound)
	}))
	t.Cleanup(origin.Close)

	for _, tc := range []struct {
		name    string
		adapter oauthHTTPAdapter
	}{
		{"live", liveOAuthHTTPAdapter{}},
		{"httptest", httptestOAuthHTTPAdapter{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, redirectTarget.URL, http.StatusFound)
		})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := oauthTestEndpoint(tc.adapter)
			auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "client_secret_basic"}
			_, err := endpoint.Refresh(context.Background(), auth, oauthTestApp("client-secret"), origin.URL, "old-refresh", "", nil, time.Second)
			var tokenError *OAuthTokenError
			if !asOAuthTokenError(err, &tokenError) || tokenError.Status != http.StatusFound {
				t.Fatalf("err = %v, want OAuthTokenError with 302", err)
			}
			if redirected != 0 {
				t.Fatalf("redirect target was contacted %d times", redirected)
			}
		})
	}
}

func TestOAuthTokenEndpointCallerTimeout(t *testing.T) {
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

	endpoint := oauthTestEndpoint(liveOAuthHTTPAdapter{})
	auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "none"}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := endpoint.Revoke(ctx, auth, nil, server.URL, "refresh-token", "refresh_token", 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want timeout", err)
	}

	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(fast.Close)
	if err := endpoint.Revoke(context.Background(), auth, nil, fast.URL, "refresh-token", "refresh_token", time.Second); err != nil {
		t.Fatalf("revoke with caller timeout: %v", err)
	}
}

func TestOAuthTokenEndpointErrorParsingAndRedaction(t *testing.T) {
	cases := []struct {
		name         string
		status       int
		body         string
		envelope     *contract.OAuthTokenResponseEnvelope
		wantMessage  string
		wantCode     string
		wantNotInMsg []string
	}{
		{
			name:         "error description takes precedence and is redacted",
			status:       http.StatusBadRequest,
			body:         `{"error":"invalid_grant","error_description":"bad code the-code with app-secret and verifier the-verifier and employer acme"}`,
			wantMessage:  "bad code [redacted] with [redacted] and verifier [redacted] and employer [redacted]",
			wantCode:     "invalid_grant",
			wantNotInMsg: []string{"the-code", "app-secret", "the-verifier", "acme"},
		},
		{
			name:   "envelope message field when success code mismatches",
			status: http.StatusOK,
			body:   `{"code":1001,"message":"provider refused app-secret"}`,
			envelope: &contract.OAuthTokenResponseEnvelope{
				DataField: "data", CodeField: "code", SuccessCode: new(0), MessageField: "message",
			},
			wantMessage:  "provider refused [redacted]",
			wantNotInMsg: []string{"app-secret"},
		},
		{
			name:        "envelope success unwraps token payload",
			status:      http.StatusOK,
			body:        `{"code":0,"data":{"access_token":"nested-token","token_type":"Bearer","expires_in":600,"scope":"a,b a"}}`,
			envelope:    &contract.OAuthTokenResponseEnvelope{DataField: "data", CodeField: "code"},
			wantMessage: "",
		},
		{
			name:        "missing access token",
			status:      http.StatusOK,
			body:        `{"token_type":"Bearer"}`,
			wantMessage: "OAuth token response is missing access_token.",
		},
		{
			name:        "non-json error falls back to status",
			status:      http.StatusBadGateway,
			body:        `<html>bad gateway</html>`,
			wantMessage: "OAuth token request failed (HTTP 502).",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var recorded recordedOAuthRequest
			endpoint := oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: oauthTestHandler(&recorded, tc.status, tc.body)})
			auth := &contract.OAuth2AuthDefinition{
				TokenEndpointAuthMethod: "client_secret_post",
				TokenResponseEnvelope:   tc.envelope,
			}
			result, err := endpoint.ExchangeCode(context.Background(), auth, oauthTestApp("app-secret"),
				"https://provider.example/token", "the-code", "https://app.example/callback",
				"the-state", "the-verifier", map[string]string{"employer": "acme"}, time.Second)
			if tc.wantMessage == "" {
				if err != nil {
					t.Fatalf("exchange: %v", err)
				}
				if result.AccessToken != "nested-token" || len(result.Scopes) != 2 || result.Scopes[0] != "a" || result.Scopes[1] != "b" {
					t.Fatalf("result = %+v", result)
				}
				return
			}
			var tokenError *OAuthTokenError
			if !asOAuthTokenError(err, &tokenError) {
				t.Fatalf("err = %v, want OAuthTokenError", err)
			}
			if tokenError.Message != tc.wantMessage {
				t.Fatalf("message = %q, want %q", tokenError.Message, tc.wantMessage)
			}
			if tc.wantCode != "" && tokenError.ProviderCode != tc.wantCode {
				t.Fatalf("provider code = %q, want %q", tokenError.ProviderCode, tc.wantCode)
			}
			for _, secret := range tc.wantNotInMsg {
				if strings.Contains(tokenError.Message, secret) {
					t.Fatalf("message leaked %q: %q", secret, tokenError.Message)
				}
			}
		})
	}
}

func TestOAuthTokenEndpointRevocationResponses(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"success", http.StatusOK, `{}`, ""},
		{"error code", http.StatusBadRequest, `{"error":"unsupported_token_type"}`, "OAuth token revocation failed (HTTP 400, unsupported_token_type)."},
		{"non-json", http.StatusServiceUnavailable, `down`, "OAuth token revocation failed (HTTP 503)."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var recorded recordedOAuthRequest
			endpoint := oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: oauthTestHandler(&recorded, tc.status, tc.body)})
			auth := &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "client_secret_basic"}
			err := endpoint.Revoke(context.Background(), auth, oauthTestApp("client-secret"),
				"https://provider.example/revoke", "refresh-token", "refresh_token", 5*time.Second)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("revoke: %v", err)
				}
				if recorded.Authorization == "" || oauthTestRequestBody(t, recorded, false)["token"] != "refresh-token" {
					t.Fatalf("request = %+v", recorded)
				}
				return
			}
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestOAuthTokenEndpointResponseSizeLimit(t *testing.T) {
	large := strings.Repeat("x", oauthTokenResponseMaxBytes+1)
	endpoint := oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: oauthTestHandler(&recordedOAuthRequest{}, http.StatusOK, large)})
	_, err := endpoint.Refresh(context.Background(), &contract.OAuth2AuthDefinition{TokenEndpointAuthMethod: "none"}, nil,
		"https://provider.example/token", "old-refresh", "", nil, time.Second)
	var tokenError *OAuthTokenError
	if !asOAuthTokenError(err, &tokenError) || tokenError.Message != "OAuth token response exceeds 1048576 bytes" {
		t.Fatalf("err = %v, want size limit error", err)
	}
}

func TestOAuthTokenEndpointResolvesEndpointTemplates(t *testing.T) {
	app := &models.OAuthApp{ExtraFields: db.JSON[map[string]string]{V: map[string]string{"host": "https://tenant.example.com/", "realm": "my realm"}}}
	got, err := resolveOAuthEndpointURL("{+host}/oauth/{realm}/token", app)
	if err != nil || got != "https://tenant.example.com/oauth/my%20realm/token" {
		t.Fatalf("got = %q, err = %v", got, err)
	}
	if _, err := resolveOAuthEndpointURL("{missing}/token", app); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("err = %v, want missing client field", err)
	}
	if _, err := resolveOAuthEndpointURL("http://provider.example/token", app); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("err = %v, want https requirement", err)
	}
}

func asOAuthTokenError(err error, target **OAuthTokenError) bool {
	if err == nil {
		return false
	}
	tokenError, ok := err.(*OAuthTokenError)
	if ok {
		*target = tokenError
	}
	return ok
}
