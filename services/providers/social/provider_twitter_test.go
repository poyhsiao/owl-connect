package social

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestTwitterReadActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath, lastQuery, lastAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("authorization")
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"title":"error","detail":"boom","errors":[{"message":"detail one"}]}`)
			return
		}
		switch r.URL.Path {
		case "/2/users/me":
			_, _ = io.WriteString(w, `{"data":{"id":"1","name":"Name","username":"user","verified":true}}`)
		case "/2/users/by/username/User":
			_, _ = io.WriteString(w, `{"data":{"id":"1","name":"Name","username":"User"}}`)
		case "/2/users":
			_, _ = io.WriteString(w, `{"data":[{"id":"1"},{"id":"2"}],"meta":{"result_count":2,"next_token":"n"}}`)
		case "/2/tweets/search/recent":
			_, _ = io.WriteString(w, `{"data":[{"id":"10","text":"hello","author_id":"1"}],"meta":{"result_count":1}}`)
		case "/2/tweets/counts/recent":
			_, _ = io.WriteString(w, `{"data":[{"start":"a","end":"b","tweet_count":5}],"meta":{"total_tweet_count":5}}`)
		case "/2/compliance/jobs":
			_, _ = io.WriteString(w, `{"data":[{"id":"j1","type":"tweets","status":"complete"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &twitterExecutor{client: server.Client(), apiURL: server.URL + "/2"}
	credentials := `{"appBearerToken":"app","userAccessToken":"user"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "twitter.user_lookup_me",
		Input:       map[string]any{"userFields": []any{"created_at", "id"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if lastPath != "/2/users/me" || lastQuery != "user.fields=created_at%2Cid" || lastAuth != "Bearer user" {
		t.Fatalf("request = %s?%s auth=%q", lastPath, lastQuery, lastAuth)
	}
	user := out.(map[string]any)["user"].(map[string]any)
	if user["id"] != "1" || user["verified"] != true {
		t.Fatalf("user = %#v", user)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.user_lookup_by_username", Input: map[string]any{"username": "@User"}, Credentials: credentials}); err != nil {
		t.Fatalf("username: %v", err)
	}
	if lastPath != "/2/users/by/username/User" {
		t.Fatalf("path = %q", lastPath)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.get_users_by_ids", Input: map[string]any{"ids": []any{"1", "2"}}, Credentials: credentials})
	if err != nil {
		t.Fatalf("users: %v", err)
	}
	if lastQuery != "ids=1%2C2" {
		t.Fatalf("query = %q", lastQuery)
	}
	if meta := out.(map[string]any)["meta"].(map[string]any); meta["resultCount"] != float64(2) || meta["nextToken"] != "n" {
		t.Fatalf("meta = %#v", meta)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.recent_search", Input: map[string]any{"query": "golang", "maxResults": float64(10)}, Credentials: credentials}); err != nil {
		t.Fatalf("search: %v", err)
	}
	if lastQuery != "max_results=10&query=golang" {
		t.Fatalf("query = %q", lastQuery)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.search_recent_counts", Input: map[string]any{"query": "golang"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if out.(map[string]any)["counts"].([]any)[0].(map[string]any)["tweetCount"] != float64(5) {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.get_compliance_jobs", Input: map[string]any{"status": "complete"}, Credentials: credentials}); err != nil {
		t.Fatalf("jobs: %v", err)
	}
	if lastAuth != "Bearer app" || lastQuery != "status=complete" {
		t.Fatalf("auth = %q query = %q", lastAuth, lastQuery)
	}

	status = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.user_lookup_me", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusForbidden
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.user_lookup_me", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.user_lookup_me", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusOK
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.full_archive_search", Input: map[string]any{"query": "x"}, Credentials: `{"userAccessToken":"user"}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestTwitterIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"title":"unauthorized"}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"id":"1","username":"user"}}`)
	}))
	t.Cleanup(server.Close)
	executor := &twitterExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"userAccessToken":"user"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
