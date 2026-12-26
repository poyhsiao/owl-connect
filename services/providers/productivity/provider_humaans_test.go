package productivity

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const humaansCredentials = `{"apiKey":"humaans-secret"}`

func newHumaansTestExecutor(t *testing.T, handler http.HandlerFunc) *humaansExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHumaansExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHumaansActions(t *testing.T) {
	t.Parallel()

	var gotAuth string
	executor := newHumaansTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("authorization")
		switch r.URL.EscapedPath() {
		case "/token-info":
			_, _ = io.WriteString(w, `{"scopes":["people:read","people:write"]}`)
		case "/me":
			_, _ = io.WriteString(w, `{"id":"p1","firstName":"Ada"}`)
		case "/people":
			q := r.URL.Query()
			if q.Get("firstName") != "Ada" || q.Get("$limit") != "10" || q.Get("$skip") != "0" || q.Get("teams") != "t1" {
				t.Errorf("people query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"total":1,"limit":10,"skip":0,"data":[{"id":"p1","firstName":"Ada"}]}`)
		case "/people/p%2F1":
			_, _ = io.WriteString(w, `{"id":"p/1"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.EscapedPath())
		}
	})

	token, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "humaans.get_token_info", Input: map[string]any{}, Credentials: humaansCredentials,
	})
	if err != nil || gotAuth != "Bearer humaans-secret" || len(token.(map[string]any)["scopes"].([]any)) != 2 {
		t.Fatalf("get_token_info = %#v, auth=%q, %v", token, gotAuth, err)
	}
	me, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "humaans.get_current_person", Input: map[string]any{}, Credentials: humaansCredentials,
	})
	if err != nil || me.(map[string]any)["person"].(map[string]any)["id"] != "p1" {
		t.Fatalf("get_current_person = %#v, %v", me, err)
	}
	people, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "humaans.list_people",
		Input: map[string]any{
			"firstName": "Ada", "limit": float64(10), "skip": float64(0), "teamId": "t1", "status": "active",
		},
		Credentials: humaansCredentials,
	})
	if err != nil || people.(map[string]any)["total"] != float64(1) || len(people.(map[string]any)["people"].([]any)) != 1 {
		t.Fatalf("list_people = %#v, %v", people, err)
	}
	person, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "humaans.get_person", Input: map[string]any{"personId": "p/1"}, Credentials: humaansCredentials,
	})
	if err != nil || person.(map[string]any)["person"].(map[string]any)["id"] != "p/1" {
		t.Fatalf("get_person = %#v, %v", person, err)
	}
}

func TestHumaansInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHumaansTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing personId", "humaans.get_person", map[string]any{}},
		{"limit too high", "humaans.list_people", map[string]any{"limit": float64(251)}},
		{"negative skip", "humaans.list_people", map[string]any{"skip": float64(-1)}},
		{"bad status", "humaans.list_people", map[string]any{"status": "unknown"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: humaansCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHumaansCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHumaansTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "humaans.get_token_info", Input: map[string]any{}, Credentials: credentials,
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
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad humaans-secret"}`, "provider_error", 502},
		{"not found", http.StatusNotFound, `{"error":"missing"}`, "provider_error", 404},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHumaansTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "humaans.get_person", Input: map[string]any{"personId": "p1"}, Credentials: humaansCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "humaans-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHumaansUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHumaansExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "humaans.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
