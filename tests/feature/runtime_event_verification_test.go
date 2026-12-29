package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

func postEvent(t *testing.T, client *laraveltest.Client, path, body, token string, headers map[string]string) *webtest.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return client.Do(req)
}

func slackSignature(secret, timestamp, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + timestamp + ":"))
	mac.Write([]byte(body))
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

func TestRuntimeSlackEventVerification(t *testing.T) {
	t.Setenv(runtime.EnvEventVerifyToken, "verify-token")
	t.Setenv(runtime.EnvSlackAppID, "A123")
	t.Setenv(runtime.EnvSlackSigningSecret, "signing-secret")
	client := tests.New(t)

	body := `{"type":"url_verification","api_app_id":"A123","challenge":"challenge-xyz"}`
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	headers := map[string]string{
		"x-slack-request-timestamp": timestamp,
		"x-slack-signature":         slackSignature("signing-secret", timestamp, body),
	}

	postEvent(t, client, "/v1/providers/slackbot/events/verify", body, "verify-token", headers).AssertStatus(200)
	postEvent(t, client, "/v1/providers/slackbot/events/verify", body, "wrong-token", headers).AssertStatus(401)
	postEvent(t, client, "/v1/providers/slackbot/events/verify", body, "verify-token", map[string]string{
		"x-slack-request-timestamp": timestamp, "x-slack-signature": "v0=" + strings.Repeat("0", 64),
	}).AssertStatus(401)
	postEvent(t, client, "/v1/providers/slackbot/events/verify", body, "verify-token", map[string]string{
		"x-slack-request-timestamp": "1000000000", "x-slack-signature": headers["x-slack-signature"],
	}).AssertStatus(401)

	mismatch := `{"type":"event_callback","api_app_id":"A999"}`
	postEvent(t, client, "/v1/providers/slackbot/events/verify", mismatch, "verify-token", map[string]string{
		"x-slack-request-timestamp": timestamp,
		"x-slack-signature":         slackSignature("signing-secret", timestamp, mismatch),
	}).AssertStatus(403)

	resp := postEvent(t, client, "/v1/providers/slackbot/events/verify", body, "verify-token", headers)
	if !strings.Contains(resp.Body, "challenge-xyz") {
		t.Fatalf("slack verify = %s, want challenge", resp.Body)
	}
}

func TestRuntimeTeamsBotEventVerification(t *testing.T) {
	t.Setenv(runtime.EnvEventVerifyToken, "verify-token")
	client := tests.New(t)

	body := `{"serviceUrl":"https://smba.trafficmanager.net/amer/","channelId":"msteams"}`
	postEvent(t, client, "/v1/providers/microsoft_teams_bot/events/verify", body, "verify-token", nil).AssertStatus(400)

	ws := client.Create(factories.Workspace)
	otherWS := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = otherWS.ID
		c.Provider = "microsoft_teams_bot"
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"appId":"foreign-bot-app"}`)
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "microsoft_teams_bot"
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"appId":"bot-app-id"}`)
	})

	jwks := newTestJWKS(t)
	keysServer := httptest.NewServer(jwks.handler("msteams"))
	t.Cleanup(keysServer.Close)
	t.Setenv(runtime.EnvBotFrameworkIssuer, "https://api.botframework.com")
	t.Setenv(runtime.EnvBotFrameworkKeysURI, keysServer.URL)

	claims := map[string]any{
		"iss": "https://api.botframework.com", "aud": "bot-app-id",
		"serviceurl": "https://smba.trafficmanager.net/amer/",
		"exp":        time.Now().Add(time.Hour).Unix(),
	}
	token := jwks.sign(t, claims)
	resp := postEvent(t, client, "/v1/providers/microsoft_teams_bot/events/verify", body, "verify-token", map[string]string{
		"x-oo-workspace-id":            strconv.FormatInt(ws.ID, 10),
		"x-botframework-authorization": "Bearer " + token,
	})
	resp.AssertStatus(200)
	var result map[string]any
	if err := json.Unmarshal([]byte(resp.Body), &result); err != nil || result["valid"] != true || result["appId"] != "bot-app-id" {
		t.Fatalf("teams verify = %s", resp.Body)
	}

	wrongAud := map[string]any{
		"iss": "https://api.botframework.com", "aud": "other-bot",
		"serviceurl": "https://smba.trafficmanager.net/amer/",
		"exp":        time.Now().Add(time.Hour).Unix(),
	}
	postEvent(t, client, "/v1/providers/microsoft_teams_bot/events/verify", body, "verify-token", map[string]string{
		"x-oo-workspace-id":            strconv.FormatInt(ws.ID, 10),
		"x-botframework-authorization": "Bearer " + jwks.sign(t, wrongAud),
	}).AssertStatus(403)

	// A token for a bot owned by another Workspace cannot verify under ws.
	foreignAud := map[string]any{
		"iss": "https://api.botframework.com", "aud": "foreign-bot-app",
		"serviceurl": "https://smba.trafficmanager.net/amer/",
		"exp":        time.Now().Add(time.Hour).Unix(),
	}
	postEvent(t, client, "/v1/providers/microsoft_teams_bot/events/verify", body, "verify-token", map[string]string{
		"x-oo-workspace-id":            strconv.FormatInt(ws.ID, 10),
		"x-botframework-authorization": "Bearer " + jwks.sign(t, foreignAud),
	}).AssertStatus(403)
}

func TestRuntimeEventVerificationRejectsOversizedBody(t *testing.T) {
	t.Setenv(runtime.EnvEventVerifyToken, "verify-token")
	t.Setenv(runtime.EnvSlackAppID, "A123")
	t.Setenv(runtime.EnvSlackSigningSecret, "signing-secret")
	client := tests.New(t)

	body := strings.Repeat("a", (64<<10)+1)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	resp := postEvent(t, client, "/v1/providers/slackbot/events/verify", body, "verify-token", map[string]string{
		"x-slack-request-timestamp": timestamp,
		"x-slack-signature":         slackSignature("signing-secret", timestamp, body),
	})
	resp.AssertStatus(413)
}
