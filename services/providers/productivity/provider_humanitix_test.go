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

const humanitixCredentials = `{"apiKey":"humanitix-secret"}`

func newHumanitixTestExecutor(t *testing.T, handler http.HandlerFunc) *humanitixExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHumanitixExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHumanitixActions(t *testing.T) {
	t.Parallel()

	var gotKey string
	executor := newHumanitixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		switch r.URL.EscapedPath() {
		case "/events":
			q := r.URL.Query()
			if q.Get("overrideLocation") != "AU" || q.Get("inFutureOnly") != "true" || q.Get("pageSize") != "20" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"events":[{"id":"e1"}],"page":1,"pageSize":20,"total":1}`)
		case "/events/e%2F1":
			_, _ = io.WriteString(w, `{"event":{"id":"e/1","name":"Show"}}`)
		case "/tags":
			_, _ = io.WriteString(w, `{"tags":[{"id":"t1"}],"page":1,"pageSize":20,"total":1}`)
		default:
			t.Errorf("unexpected path %s", r.URL.EscapedPath())
		}
	})

	events, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "humanitix.list_events",
		Input: map[string]any{
			"pageSize": float64(20), "inFutureOnly": true, "overrideLocation": "au",
		},
		Credentials: humanitixCredentials,
	})
	if err != nil || gotKey != "humanitix-secret" {
		t.Fatalf("list_events: %v, key=%q", err, gotKey)
	}
	if events.(map[string]any)["pagination"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("events = %#v", events)
	}
	event, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "humanitix.get_event", Input: map[string]any{"eventId": "e/1"}, Credentials: humanitixCredentials,
	})
	if err != nil || event.(map[string]any)["event"].(map[string]any)["name"] != "Show" {
		t.Fatalf("get_event = %#v, %v", event, err)
	}
	tags, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "humanitix.list_tags", Input: map[string]any{"page": float64(1)}, Credentials: humanitixCredentials,
	})
	if err != nil || len(tags.(map[string]any)["tags"].([]any)) != 1 {
		t.Fatalf("list_tags = %#v, %v", tags, err)
	}
}

func TestHumanitixInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHumanitixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing eventId", "humanitix.get_event", map[string]any{}},
		{"page too low", "humanitix.list_events", map[string]any{"page": float64(0)}},
		{"pageSize too high", "humanitix.list_events", map[string]any{"pageSize": float64(101)}},
		{"bad location", "humanitix.list_events", map[string]any{"overrideLocation": "AUSTRALIA"}},
		{"bad tags page", "humanitix.list_tags", map[string]any{"page": float64(0)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: humanitixCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHumanitixCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHumanitixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "humanitix.list_tags", Input: map[string]any{}, Credentials: credentials,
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
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad humanitix-secret"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHumanitixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "humanitix.list_tags", Input: map[string]any{}, Credentials: humanitixCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "humanitix-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHumanitixUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHumanitixExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "humanitix.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
