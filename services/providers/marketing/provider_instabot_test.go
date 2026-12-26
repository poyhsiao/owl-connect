package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const instabotCredentials = `{"apiKey":"instabot-secret","masterApiKey":"instabot-master"}`

func newInstabotTestExecutor(t *testing.T, handler http.HandlerFunc) *instabotExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewInstabotExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestInstabotActions(t *testing.T) {
	t.Parallel()
	var gotKey, gotMaster, gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	executor := newInstabotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotMaster = r.Header.Get("x-instabot-api-key"), r.Header.Get("authorization")
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		switch {
		case gotPath == "/users" && gotMethod == http.MethodPost:
			_, _ = io.WriteString(w, `{"apiStatusCode":"Success","data":{"objectId":7}}`)
		case gotPath == "/users" && gotMethod == http.MethodGet:
			_, _ = io.WriteString(w, `{"apiStatusCode":"Success","data":[{"id":7}],"hasMoreRecords":false,"totalCount":1}`)
		case gotPath == "/users/lastUpdated":
			_, _ = io.WriteString(w, `{"apiStatusCode":"Success","data":[{"id":7}]}`)
		case gotPath == "/users/7" && gotMethod == http.MethodGet:
			_, _ = io.WriteString(w, `{"apiStatusCode":"Success","data":{"id":7}}`)
		case gotPath == "/users/7" && (gotMethod == http.MethodPut || gotMethod == http.MethodDelete):
			_, _ = io.WriteString(w, `{"apiStatusCode":"Success"}`)
		case gotPath == "/users/7/restore" || (gotPath == "/users/7" && gotMethod == http.MethodPost):
			_, _ = io.WriteString(w, `{"apiStatusCode":"Success"}`)
		default:
			t.Errorf("unexpected %s %s", gotMethod, gotPath)
		}
	})

	created, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "instabot.create_user",
		Input:       map[string]any{"userName": "ada", "userPassword": "secret"},
		Credentials: instabotCredentials,
	})
	if err != nil || gotKey != "instabot-secret" || gotMaster != "X-Instabot-Master-Api-Key instabot-master" || created.(map[string]any)["userId"] != float64(7) {
		t.Fatalf("create_user = %#v, key=%q master=%q, %v", created, gotKey, gotMaster, err)
	}
	users, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instabot.list_users", Input: map[string]any{"limit": float64(10), "resolve": []any{"tags", "groups"}},
		Credentials: instabotCredentials,
	})
	if err != nil || users.(map[string]any)["totalCount"] != float64(1) ||
		!strings.Contains(gotQuery, "resolve=tags%2Cgroups") || !strings.Contains(gotQuery, "type=all") {
		t.Fatalf("list_users = %#v, query=%q, %v", users, gotQuery, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instabot.list_updated_users", Input: map[string]any{"since": "2026-01-01"}, Credentials: instabotCredentials,
	})
	if err != nil || gotPath != "/users/lastUpdated" || gotQuery != "since=2026-01-01&type=all" {
		t.Fatalf("list_updated_users = %s?%s, %v", gotPath, gotQuery, err)
	}
	user, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instabot.get_user", Input: map[string]any{"userId": float64(7)}, Credentials: instabotCredentials,
	})
	if err != nil || user.(map[string]any)["user"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("get_user = %#v, %v", user, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instabot.update_user", Input: map[string]any{"userId": float64(7), "name": "Ada"}, Credentials: instabotCredentials,
	})
	if err != nil || gotMethod != http.MethodPut || gotBody["userId"] != nil || gotBody["name"] != "Ada" {
		t.Fatalf("update_user = %s %#v, %v", gotMethod, gotBody, err)
	}
	deleted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instabot.delete_user", Input: map[string]any{"userId": float64(7)}, Credentials: instabotCredentials,
	})
	if err != nil || gotMethod != http.MethodDelete || deleted.(map[string]any)["status"].(map[string]any)["apiStatusCode"] != "Success" {
		t.Fatalf("delete_user = %#v, %v", deleted, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instabot.restore_user", Input: map[string]any{"userId": float64(7)}, Credentials: instabotCredentials,
	})
	if err != nil || gotPath != "/users/7/restore" {
		t.Fatalf("restore_user = %s, %v", gotPath, err)
	}
}

func TestInstabotInputValidation(t *testing.T) {
	t.Parallel()
	executor := newInstabotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing userName", "instabot.create_user", map[string]any{"userPassword": "x"}},
		{"missing userId", "instabot.get_user", map[string]any{}},
		{"invalid userId", "instabot.delete_user", map[string]any{"userId": "abc"}},
		{"update without fields", "instabot.update_user", map[string]any{"userId": float64(7)}},
		{"missing since", "instabot.list_updated_users", map[string]any{}},
		{"negative skip", "instabot.list_users", map[string]any{"skip": float64(-1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: instabotCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestInstabotCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := newInstabotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"instabot-secret"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "instabot.list_users", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"apiStatusMessage":"slow instabot-secret"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"apiStatusMessage":"bad instabot-secret"}`, "provider_error", 502},
		{"api status error", http.StatusOK, `{"apiStatusCode":"Error","apiStatusMessage":"bad password"}`, "provider_error", 502},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newInstabotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "instabot.list_users", Input: map[string]any{}, Credentials: instabotCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && (strings.Contains(runtimeError.Message, "instabot-secret") || strings.Contains(runtimeError.Message, "instabot-master")) {
				t.Fatalf("error leaked secret: %v", err)
			}
		})
	}
}

func TestInstabotUnknownAction(t *testing.T) {
	t.Parallel()
	_, err := NewInstabotExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "instabot.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
