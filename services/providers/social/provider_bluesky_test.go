package social

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

const blueskyTestCredentials = `{"apiKey":"app-password","handle":"alice.bsky.social"}`

const blueskyTestSession = `{"accessJwt":"access-token","refreshJwt":"refresh-token","handle":"alice.bsky.social","did":"did:plc:alice"}`

func newBlueskyTestExecutor(t *testing.T, handler http.HandlerFunc) *blueskyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBlueskyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

// blueskySessionHandler answers the session endpoint and delegates every other
// request to action.
func blueskySessionHandler(t *testing.T, action http.HandlerFunc) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == blueskyCreateSessionPath {
			if r.Method != http.MethodPost {
				t.Errorf("session method = %s", r.Method)
			}
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			if body["identifier"] != "alice.bsky.social" || body["password"] != "app-password" {
				t.Errorf("session body = %v", body)
			}
			_, _ = io.WriteString(w, blueskyTestSession)

			return
		}
		action(w, r)
	}
}

func TestBlueskyActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		payload string
		check   func(*testing.T, *http.Request, any)
	}{
		{
			name:    "get profile",
			action:  "bluesky.get_profile",
			input:   map[string]any{"actor": "alice.bsky.social"},
			path:    "/xrpc/app.bsky.actor.getProfile",
			payload: `{"did":"did:plc:alice","handle":"alice.bsky.social","displayName":"Alice"}`,
			check: func(t *testing.T, r *http.Request, out any) {
				if got := r.URL.Query().Get("actor"); got != "alice.bsky.social" {
					t.Errorf("actor = %q", got)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer access-token" {
					t.Errorf("Authorization = %q", got)
				}
				profile := out.(map[string]any)["profile"].(map[string]any)
				if profile["displayName"] != "Alice" {
					t.Errorf("profile = %#v", profile)
				}
			},
		},
		{
			name:   "search posts",
			action: "bluesky.search_posts",
			input: map[string]any{
				"q": "golang", "sort": "latest", "lang": "en", "limit": float64(5),
				"tag": []any{"go", "testing"}, "cursor": "c1",
			},
			path:    "/xrpc/app.bsky.feed.searchPosts",
			payload: `{"posts":[{"uri":"at://post/1"}],"cursor":"c2","hitsTotal":1}`,
			check: func(t *testing.T, r *http.Request, out any) {
				query := r.URL.Query()
				for name, want := range map[string]string{"q": "golang", "sort": "latest", "lang": "en", "limit": "5", "cursor": "c1"} {
					if got := query.Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				if tags := query["tag"]; len(tags) != 2 || tags[0] != "go" || tags[1] != "testing" {
					t.Errorf("tag = %v", tags)
				}
				record := out.(map[string]any)
				if record["cursor"] != "c2" || record["hitsTotal"] != float64(1) {
					t.Errorf("record = %#v", record)
				}
				if posts := record["posts"].([]any); len(posts) != 1 {
					t.Errorf("posts = %#v", posts)
				}
			},
		},
		{
			name:    "get timeline",
			action:  "bluesky.get_timeline",
			input:   map[string]any{"algorithm": "feed", "limit": float64(2), "cursor": "c1"},
			path:    "/xrpc/app.bsky.feed.getTimeline",
			payload: `{"feed":[{"post":{"uri":"at://post/1"}}],"cursor":"c2"}`,
			check: func(t *testing.T, r *http.Request, out any) {
				query := r.URL.Query()
				if query.Get("algorithm") != "feed" || query.Get("limit") != "2" || query.Get("cursor") != "c1" {
					t.Errorf("query = %v", query)
				}
				record := out.(map[string]any)
				if record["cursor"] != "c2" || len(record["feed"].([]any)) != 1 {
					t.Errorf("record = %#v", record)
				}
			},
		},
		{
			name:   "create text post",
			action: "bluesky.create_text_post",
			input: map[string]any{
				"text":      "hello",
				"createdAt": "2026-12-23T00:00:00.000Z",
				"langs":     []any{"en", "zh"},
				"tags":      []any{"greeting"},
				"facets":    []any{map[string]any{"index": map[string]any{"byteStart": float64(0)}}},
				"reply":     map[string]any{"root": map[string]any{"uri": "at://root", "cid": "cid0"}},
				"labels":    map[string]any{"$type": "com.atproto.label.defs#selfLabels"},
			},
			path:    "/xrpc/com.atproto.repo.createRecord",
			payload: `{"uri":"at://post/1","cid":"cid1","validationStatus":"valid","commit":{"cid":"cid2"}}`,
			check: func(t *testing.T, r *http.Request, out any) {
				if r.Method != http.MethodPost {
					t.Errorf("method = %s", r.Method)
				}
				var body map[string]any
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &body)
				if body["repo"] != "did:plc:alice" || body["collection"] != "app.bsky.feed.post" {
					t.Errorf("body = %#v", body)
				}
				record := body["record"].(map[string]any)
				if record["$type"] != "app.bsky.feed.post" || record["text"] != "hello" || record["createdAt"] != "2026-12-23T00:00:00.000Z" {
					t.Errorf("record = %#v", record)
				}
				if langs := record["langs"].([]any); len(langs) != 2 || langs[1] != "zh" {
					t.Errorf("langs = %#v", langs)
				}
				if record["reply"] == nil || record["labels"] == nil || record["facets"] == nil {
					t.Errorf("optional record fields missing: %#v", record)
				}
				result := out.(map[string]any)
				if result["uri"] != "at://post/1" || result["cid"] != "cid1" || result["validationStatus"] != "valid" {
					t.Errorf("result = %#v", result)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			// The handler runs while the request is in flight, so the request and
			// output are checked after Execute returns.
			var captured *http.Request
			executor := newBlueskyTestExecutor(t, blueskySessionHandler(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != test.path {
					t.Errorf("path = %q", r.URL.Path)
				}
				// Buffer the body so the check can inspect it after the handler
				// returns and the server closes the request.
				raw, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(raw))
				captured = r
				_, _ = io.WriteString(w, test.payload)
			}))
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: blueskyTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			test.check(t, captured, out)
		})
	}
}

func TestBlueskyInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBlueskyTestExecutor(t, blueskySessionHandler(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected action request %s", r.URL.Path)
	}))

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing actor", "bluesky.get_profile", map[string]any{}},
		{"missing query", "bluesky.search_posts", map[string]any{}},
		{"limit too low", "bluesky.search_posts", map[string]any{"q": "x", "limit": float64(0)}},
		{"limit too high", "bluesky.get_timeline", map[string]any{"limit": float64(101)}},
		{"fractional limit", "bluesky.get_timeline", map[string]any{"limit": 1.5}},
		{"missing text", "bluesky.create_text_post", map[string]any{}},
		{"text too many bytes", "bluesky.create_text_post", map[string]any{"text": strings.Repeat("a", blueskyPostTextMaxBytes+1)}},
		{"text too many graphemes", "bluesky.create_text_post", map[string]any{"text": strings.Repeat("a", blueskyPostTextMaxGraphemes+1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: blueskyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBlueskyUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		status  int
		session bool
		code    string
		want    int
	}{
		{"session unauthorized", http.StatusUnauthorized, true, "provider_error", 502},
		{"session rate limited", http.StatusTooManyRequests, true, "rate_limited", 429},
		{"action bad request", http.StatusBadRequest, false, "provider_error", 400},
		{"action unauthorized", http.StatusUnauthorized, false, "provider_error", 502},
		{"action rate limited", http.StatusTooManyRequests, false, "rate_limited", 429},
		{"action server error", http.StatusInternalServerError, false, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBlueskyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if test.session || r.URL.Path == blueskyCreateSessionPath {
					w.WriteHeader(test.status)
					_, _ = io.WriteString(w, `{"error":"UpstreamFailure","message":"upstream failed"}`)

					return
				}
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"error":"InvalidRequest","message":"bad request"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bluesky.get_profile", Input: map[string]any{"actor": "alice"}, Credentials: blueskyTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBlueskyInvalidResponse(t *testing.T) {
	t.Parallel()

	executor := newBlueskyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == blueskyCreateSessionPath {
			_, _ = io.WriteString(w, `{"accessJwt":"a","refreshJwt":"r","handle":"h","did":"d"}`)

			return
		}
		_, _ = io.WriteString(w, `not json`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bluesky.get_profile", Input: map[string]any{"actor": "alice"}, Credentials: blueskyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBlueskyCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBlueskyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"app-password"}`, `{"apiKey":"app-password","handle":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bluesky.get_profile", Input: map[string]any{"actor": "alice"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBlueskyGraphemeCount(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		text string
		want int
	}{
		{"", 0},
		{"abc", 3},
		{"e\u0301", 1},
		{"\U0001F469\u200D\U0001F4BB", 1},
		{"a\u200Db", 2},
		{"\U0001F1FA\u200D\U0001F1F8", 2},
		{"\U0001F1FA\U0001F1F8", 1},
		{"a\r\nb", 3},
	} {
		if got := blueskyGraphemeCount(test.text); got != test.want {
			t.Errorf("blueskyGraphemeCount(%q) = %d, want %d", test.text, got, test.want)
		}
	}
}

func TestBlueskyProxyRedactsSecret(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, blueskySessionHandler(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"echo":"app-password access-token refresh-token"}`)
	}))
	proxy := NewBlueskyProxy()
	proxy.executor.client = server.Client()
	proxy.executor.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()
	response, err := proxy.Proxy(ctx, contract.ProxyRequest{
		Method:      http.MethodGet,
		Path:        "/xrpc/app.bsky.feed.getTimeline",
		Credentials: blueskyTestCredentials,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	body := string(response.Body)
	if strings.Contains(body, "app-password") || strings.Contains(body, "access-token") || strings.Contains(body, "refresh-token") {
		t.Fatalf("proxy response leaked credentials: %s", body)
	}
}

func TestBlueskyUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBlueskyExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bluesky.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
