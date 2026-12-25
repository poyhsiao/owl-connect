package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const beehiivTestCredentials = `{"apiKey":"secret"}`

func newBeehiivTestExecutor(t *testing.T, handler http.HandlerFunc) *beehiivExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBeehiivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBeehiivListPostsQuery(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newBeehiivTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/publications/pub-1/posts" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[],"limit":5,"page":2}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beehiiv.list_posts", Credentials: beehiivTestCredentials,
		Input: map[string]any{
			"publicationId":  "pub-1",
			"limit":          float64(5),
			"page":           float64(2),
			"direction":      "asc",
			"expand":         []any{"stats", "free_web_content"},
			"contentTags":    []any{"news"},
			"slugs":          []any{"hello"},
			"authors":        []any{"ada"},
			"premiumTiers":   []any{"Gold"},
			"audience":       "premium",
			"platform":       "email",
			"status":         "confirmed",
			"orderBy":        "publish_date",
			"hiddenFromFeed": "true",
		},
	})
	if err != nil {
		t.Fatalf("list_posts: %v", err)
	}
	for name, want := range map[string]string{
		"limit": "5", "page": "2", "direction": "asc", "audience": "premium",
		"platform": "email", "status": "confirmed", "order_by": "publish_date", "hidden_from_feed": "true",
	} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string][]string{
		"expand":         {"stats", "free_web_content"},
		"content_tags[]": {"news"},
		"slugs[]":        {"hello"},
		"authors[]":      {"ada"},
		"premium_tiers":  {"Gold"},
	} {
		got := gotQuery[name]
		if len(got) != len(want) {
			t.Errorf("query %s = %v, want %v", name, got, want)
			continue
		}
		for index := range want {
			if got[index] != want[index] {
				t.Errorf("query %s = %v, want %v", name, got, want)
			}
		}
	}
	if out.(map[string]any)["page"] != float64(2) {
		t.Fatalf("output = %#v", out)
	}
}

func TestBeehiivGetSubscription(t *testing.T) {
	t.Parallel()

	executor := newBeehiivTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/publications/pub-1/subscriptions/sub-1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query()["expand[]"]; len(got) != 2 || got[0] != "stats" || got[1] != "tags" {
			t.Errorf("expand[] = %v", got)
		}
		_, _ = io.WriteString(w, `{"data":{"id":"sub-1"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beehiiv.get_subscription", Credentials: beehiivTestCredentials,
		Input: map[string]any{"publicationId": "pub-1", "subscriptionId": "sub-1", "expand": []any{"stats", "tags"}},
	})
	if err != nil || out.(map[string]any)["data"].(map[string]any)["id"] != "sub-1" {
		t.Fatalf("get_subscription = %#v, %v", out, err)
	}
}

func TestBeehiivInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBeehiivTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"list_posts missing publication", "beehiiv.list_posts", nil},
		{"get_post missing post", "beehiiv.get_post", map[string]any{"publicationId": "pub-1"}},
		{"get_publication missing id", "beehiiv.get_publication", nil},
		{"non-integer limit", "beehiiv.list_publications", map[string]any{"limit": "5"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: beehiivTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBeehiivUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"errors":[{"message":"bad filter"}]}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusNotFound, `{}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newBeehiivTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "beehiiv.list_publications", Credentials: beehiivTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestBeehiivInvalidJSON(t *testing.T) {
	t.Parallel()

	executor := newBeehiivTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beehiiv.list_publications", Credentials: beehiivTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBeehiivCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBeehiivTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "beehiiv.list_publications", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
