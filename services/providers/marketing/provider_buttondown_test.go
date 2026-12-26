package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const buttondownTestCredentials = `{"apiKey":"secret"}`

func newButtondownTestExecutor(t *testing.T, handler http.HandlerFunc) *buttondownExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewButtondownExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestButtondownGetAccount(t *testing.T) {
	t.Parallel()

	executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/accounts/me" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Token secret" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{"username":"owl","email_address":"owl@example.com"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "buttondown.get_account", Credentials: buttondownTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if out.(map[string]any)["username"] != "owl" {
		t.Fatalf("output = %#v", out)
	}
}

func TestButtondownListSubscribersQuery(t *testing.T) {
	t.Parallel()

	var query url.Values
	executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/subscribers" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"count":1,"next":"https://api.buttondown.com/v1/subscribers?page=2","results":[{"id":"sub-1","email_address":"a@b.co","metadata":{"tier":"gold"},"tags":["news",7]}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "buttondown.list_subscribers", Credentials: buttondownTestCredentials,
		Input: map[string]any{
			"page":          float64(2),
			"email_address": "a@b.co",
			"type":          "regular",
			"tag":           []any{"news", "beta"},
			"date__start":   "2026-01-01",
			"date__end":     "2026-02-01",
		},
	})
	if err != nil {
		t.Fatalf("list_subscribers: %v", err)
	}
	for name, want := range map[string]string{
		"page": "2", "email_address": "a@b.co", "type": "regular",
		"date__start": "2026-01-01", "date__end": "2026-02-01",
	} {
		if got := query.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	if tags := query["tag"]; len(tags) != 2 || tags[0] != "news" || tags[1] != "beta" {
		t.Errorf("tag = %v", tags)
	}
	subscriber := out.(map[string]any)["subscribers"].([]any)[0].(map[string]any)
	if subscriber["id"] != "sub-1" || subscriber["metadata"].(map[string]any)["tier"] != "gold" {
		t.Fatalf("subscriber = %#v", subscriber)
	}
	if tags := subscriber["tags"].([]string); len(tags) != 1 || tags[0] != "news" {
		t.Fatalf("tags = %v", tags)
	}
	page := out.(map[string]any)["page"].(map[string]any)
	if page["count"] != float64(1) || page["next"] != "https://api.buttondown.com/v1/subscribers?page=2" {
		t.Fatalf("page = %#v", page)
	}
}

func TestButtondownCreateSubscriber(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/subscribers" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("X-Buttondown-Collision-Behavior"); got != "overwrite" {
			t.Errorf("collision header = %q", got)
		}
		if got := r.Header.Get("X-Buttondown-Bypass-Firewall"); got != "true" {
			t.Errorf("bypass header = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"id":"sub-2","email_address":"new@example.com"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "buttondown.create_subscriber", Credentials: buttondownTestCredentials,
		Input: map[string]any{
			"email_address":      "new@example.com",
			"notes":              "vip",
			"tags":               []any{"news"},
			"collision_behavior": "overwrite",
			"bypass_firewall":    true,
		},
	})
	if err != nil {
		t.Fatalf("create_subscriber: %v", err)
	}
	if body["email_address"] != "new@example.com" || body["notes"] != "vip" {
		t.Fatalf("body = %#v", body)
	}
	if _, ok := body["referrer_url"]; ok {
		t.Fatalf("body included absent field: %#v", body)
	}
	if out.(map[string]any)["subscriber"].(map[string]any)["id"] != "sub-2" {
		t.Fatalf("output = %#v", out)
	}
}

func TestButtondownDeleteTag(t *testing.T) {
	t.Parallel()

	executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/tags/tag-1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "buttondown.delete_tag", Credentials: buttondownTestCredentials,
		Input: map[string]any{"id": "tag-1"},
	})
	if err != nil {
		t.Fatalf("delete_tag: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["id"] != "tag-1" {
		t.Fatalf("output = %#v", out)
	}
}

func TestButtondownInputErrors(t *testing.T) {
	t.Parallel()

	executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"get_subscriber missing id", "buttondown.get_subscriber", nil},
		{"get_tag missing id", "buttondown.get_tag", map[string]any{"id": " "}},
		{"delete_subscriber missing id", "buttondown.delete_subscriber", nil},
		{"non-integer page", "buttondown.list_newsletters", map[string]any{"page": "2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: buttondownTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestButtondownUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		code   string
		want   int
	}{
		{http.StatusBadRequest, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusNotFound, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"detail":["bad key","retry"]}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "buttondown.get_account", Credentials: buttondownTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestButtondownNonObjectResponse(t *testing.T) {
	t.Parallel()

	executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "buttondown.get_account", Credentials: buttondownTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestButtondownCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newButtondownTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "buttondown.get_account", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
