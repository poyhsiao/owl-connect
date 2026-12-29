package feature_test

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/model"

	"app/models"
	"app/services/runtime"
)

// BDD local-oauth.feature scenario 35
// A formerly oauth2-only provider (Zoom) is authorized through the local OAuth
// flow and its Runtime action succeeds with the resulting Connection.
func TestOAuthZoomProviderConnectionAndAction(t *testing.T) {
	client, ws, _, browser := oauthFlowFixture(t)
	configureOAuthAppForFlow(t, browser, "zoom", "zoom-client-id", "zoom-client-secret", nil)

	redirect, state := startOAuthConnectionRequest(t, browser, "zoom", "", "/console/connections")
	if redirect.Scheme != "https" || redirect.Host != "zoom.us" || redirect.Path != "/oauth/authorize" {
		t.Fatalf("authorization URL = %s", redirect)
	}
	query := redirect.Query()
	if query.Get("client_id") != "zoom-client-id" || query.Get("state") != state || query.Get("response_type") != "code" ||
		query.Get("scope") != "user:read:user meeting:read:list_meetings meeting:write:meeting meeting:update:meeting" {
		t.Fatalf("authorization query = %v", query)
	}

	fake := &oauthFakeServer{respond: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		switch r.URL.Path {
		case "/oauth/token":
			w.Header().Set("content-type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"zoom-access-token","refresh_token":"zoom-refresh-token","token_type":"Bearer","expires_in":3600,"scope":"user:read:user"}`)
		case "/v2/users/me":
			w.Header().Set("content-type", "application/json")
			_, _ = io.WriteString(w, `{"id":"zoom-user-1","email":"ada@example.com","first_name":"Ada","last_name":"Lovelace","display_name":"Ada","type":2,"status":"active","timezone":"UTC"}`)
		default:
			http.NotFound(w, r)
		}
	}}
	httpServer := httptest.NewServer(fake)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)

	browser.Get("/oauth/callback?code=zoom-code&state="+url.QueryEscape(state)).AssertFlash("status", "Connected zoom (default).")

	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("provider", "zoom").
		WhereEq("name", "default").
		First(client.Context())
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if connection.AuthType != models.AuthOAuth2 || connection.Status != models.ConnectionActive || connection.Revision != 1 {
		t.Fatalf("connection = %+v", connection)
	}

	token, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	_ = token
	response := client.WithToken(plain).PostJSON("/v1/actions/zoom.get_user", map[string]any{"input": map[string]any{}})
	response.AssertStatus(http.StatusOK)
	for _, expected := range []string{"zoom-user-1", "ada@example.com"} {
		if !strings.Contains(response.Body, expected) {
			t.Fatalf("action response missing %q: %s", expected, response.Body)
		}
	}
	for _, secret := range []string{"zoom-access-token", "zoom-refresh-token", "zoom-client-secret"} {
		if strings.Contains(response.Body, secret) {
			t.Fatalf("action response leaked %q: %s", secret, response.Body)
		}
	}

	var tokenRequest, apiRequest oauthRecordedRequest
	for _, request := range fake.recorded() {
		switch request.Path {
		case "/oauth/token":
			tokenRequest = request
		case "/v2/users/me":
			apiRequest = request
		}
	}
	expectedBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("zoom-client-id:zoom-client-secret"))
	if tokenRequest.Method != http.MethodPost || tokenRequest.Authorization != expectedBasic {
		t.Fatalf("token request = %+v", tokenRequest)
	}
	form, err := url.ParseQuery(string(tokenRequest.Body))
	if err != nil {
		t.Fatalf("parse token form: %v", err)
	}
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "zoom-code" ||
		form.Get("redirect_uri") != oauthTestCallbackURL || form.Has("client_secret") {
		t.Fatalf("token form = %v", form)
	}
	if apiRequest.Method != http.MethodGet || apiRequest.Authorization != "Bearer zoom-access-token" {
		t.Fatalf("Zoom API request = %+v", apiRequest)
	}

	run, err := model.Query[models.Run]().Scope(models.RunForWorkspace(ws.ID)).OrderByDesc("id").First(client.Context())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.Status != models.RunSuccess {
		t.Fatalf("run status = %s, error = %v", run.Status, run.ErrorMessage)
	}
	runText := runTextOf(run)
	for _, secret := range []string{"zoom-access-token", "zoom-refresh-token", "zoom-client-secret"} {
		if strings.Contains(runText, secret) {
			t.Fatalf("run audit leaked %q: %s", secret, runText)
		}
	}
}
