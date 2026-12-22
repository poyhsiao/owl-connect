package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

func teamsBotTestExecutor(server *httptest.Server) *teamsBotExecutor {
	return &teamsBotExecutor{
		client:        server.Client(),
		now:           func() time.Time { return time.Unix(1000, 0) },
		tokens:        make(map[string]teamsBotToken),
		loginEndpoint: server.URL,
		serviceHosts:  []string{"127.0.0.1"},
	}
}

func teamsBotTestCredentials(server *httptest.Server, serviceURL string) string {
	if serviceURL == "" {
		serviceURL = server.URL
	}

	return fmt.Sprintf(`{"appId":"app","clientSecret":"secret","tenantId":"tenant","serviceUrl":%q}`, serviceURL)
}

func TestMicrosoftTeamsBotSendsMessagesAndCachesToken(t *testing.T) {
	t.Parallel()
	var tokenRequests, activityRequests int
	var activityPath, activityBody, authorization string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token"):
			tokenRequests++
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse token form: %v", err)
			}
			if r.Form.Get("grant_type") != "client_credentials" ||
				r.Form.Get("client_id") != "app" ||
				r.Form.Get("client_secret") != "secret" ||
				r.Form.Get("scope") != teamsBotPublicCloud.scope {
				t.Errorf("unexpected token form: %v", r.Form)
			}
			_, _ = io.WriteString(w, `{"access_token":"token-1","expires_in":3600}`)
		case strings.Contains(r.URL.Path, "/activities"):
			activityRequests++
			activityPath = r.URL.Path
			authorization = r.Header.Get("authorization")
			raw, _ := io.ReadAll(r.Body)
			activityBody = string(raw)
			_, _ = io.WriteString(w, `{"id":"activity-1"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	executor := teamsBotTestExecutor(server)
	credentials := teamsBotTestCredentials(server, "")

	for range 2 {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "microsoft_teams_bot.send_message",
			Input:       map[string]any{"conversationId": "conv;messageid=9", "threadId": "42", "text": "hello"},
			Credentials: credentials,
		})
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		record, ok := out.(map[string]any)
		if !ok || record["id"] != "activity-1" {
			t.Fatalf("out = %#v, want id activity-1", out)
		}
	}
	if tokenRequests != 1 {
		t.Fatalf("token requests = %d, want 1 (cached)", tokenRequests)
	}
	if activityRequests != 2 {
		t.Fatalf("activity requests = %d, want 2", activityRequests)
	}
	if activityPath != "/v3/conversations/conv;messageid=42/activities" {
		t.Fatalf("activity path = %q", activityPath)
	}
	if authorization != "Bearer token-1" {
		t.Fatalf("authorization = %q", authorization)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(activityBody), &body); err != nil {
		t.Fatalf("activity body: %v", err)
	}
	if body["type"] != "message" || body["text"] != "hello" || body["textFormat"] != "markdown" {
		t.Fatalf("activity body = %#v", body)
	}
}

func TestMicrosoftTeamsBotRejectsForeignServiceHosts(t *testing.T) {
	t.Parallel()
	executor := NewTeamsBotExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "microsoft_teams_bot.send_message",
		Input:       map[string]any{"conversationId": "conv", "text": "hello"},
		Credentials: `{"appId":"app","clientSecret":"secret","tenantId":"tenant","serviceUrl":"https://example.com"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "microsoft_teams_bot.send_message",
		Input:       map[string]any{"conversationId": "conv", "text": "hello", "serviceUrl": "http://smba.trafficmanager.net"},
		Credentials: `{"appId":"app","clientSecret":"secret","tenantId":"tenant"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "microsoft_teams_bot.send_message",
		Input:       map[string]any{"conversationId": "conv", "text": "hello", "threadId": "abc"},
		Credentials: `{"appId":"app","clientSecret":"secret","tenantId":"tenant","serviceUrl":"https://smba.trafficmanager.net/teams"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestMicrosoftTeamsBotIdentityMintsTokenWithoutCache(t *testing.T) {
	t.Parallel()
	tokenRequests := 0
	reject := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenRequests++
		if reject {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"bad secret\r\ntrace"}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"token-1","expires_in":3600}`)
	}))
	executor := teamsBotTestExecutor(server)
	credentials := teamsBotTestCredentials(server, "")

	for range 2 {
		identity, err := executor.QueryIdentity(context.Background(), credentials)
		if err != nil {
			t.Fatalf("query identity: %v", err)
		}
		if identity != "app" {
			t.Fatalf("identity = %q, want app", identity)
		}
	}
	if tokenRequests != 2 {
		t.Fatalf("token requests = %d, want 2 (validation never uses the cache)", tokenRequests)
	}

	reject = true
	_, err := executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMicrosoftTeamsBotCreatesConversation(t *testing.T) {
	t.Parallel()
	var body map[string]any
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token"):
			_, _ = io.WriteString(w, `{"access_token":"token-1","expires_in":3600}`)
		case r.URL.Path == "/v3/conversations":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			_, _ = io.WriteString(w, `{"id":"conversation-1","activityId":"activity-1","serviceUrl":"https://smba.trafficmanager.net/teams/"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	executor := teamsBotTestExecutor(server)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "microsoft_teams_bot.create_conversation",
		Input:       map[string]any{"memberId": "member", "teamId": "team", "text": "hello"},
		Credentials: teamsBotTestCredentials(server, ""),
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "microsoft_teams_bot.create_conversation",
		Input:       map[string]any{"memberId": "member", "text": "hello"},
		Credentials: teamsBotTestCredentials(server, ""),
	})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	record, _ := out.(map[string]any)
	if record["id"] != "conversation-1" || record["activityId"] != "activity-1" {
		t.Fatalf("out = %#v", out)
	}
	if body["isGroup"] != false || body["tenantId"] != "tenant" {
		t.Fatalf("body = %#v", body)
	}
	activity, _ := body["activity"].(map[string]any)
	if activity["text"] != "hello" {
		t.Fatalf("activity = %#v", activity)
	}
}
