package social

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHackerNewsExecutorFirebaseAlgoliaAndTree(t *testing.T) {
	t.Parallel()
	items := map[string]string{
		"1": `{"id":1,"type":"story","title":"Root","by":"alice","score":10,"time":1700000000,"kids":[2,3]}`,
		"2": `{"id":2,"type":"comment","by":"bob","parent":1,"time":1700000100,"kids":[4],"text":"` + strings.Repeat(
			"x",
			600,
		) + `"}`,
		"3": `{"id":3,"type":"comment","by":"carol","parent":1,"kids":[]}`,
		"4": `{"id":4,"type":"comment","by":"dave","parent":2,"text":"leaf"}`,
	}
	var firebasePaths []string
	var algoliaQueries []url.Values
	forcedStatus := 0
	forcedBody := ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if forcedStatus != 0 {
			w.WriteHeader(forcedStatus)
			_, _ = io.WriteString(w, forcedBody)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v0/") {
			path := strings.TrimPrefix(r.URL.Path, "/v0/")
			firebasePaths = append(firebasePaths, path+"?"+r.URL.RawQuery)
			switch {
			case strings.HasSuffix(path, "stories.json"):
				_, _ = io.WriteString(w, `[1,2,3]`)
			case path == "maxitem.json":
				_, _ = io.WriteString(w, `42`)
			case path == "updates.json":
				_, _ = io.WriteString(w, `{"items":[1],"profiles":["alice"]}`)
			case strings.HasPrefix(path, "item/"):
				id := strings.TrimSuffix(strings.TrimPrefix(path, "item/"), ".json")
				body, ok := items[id]
				if !ok {
					_, _ = io.WriteString(w, `null`)
					return
				}
				_, _ = io.WriteString(w, body)
			case strings.HasPrefix(path, "user/"):
				if strings.Contains(path, "ghost") {
					_, _ = io.WriteString(w, `null`)
					return
				}
				_, _ = io.WriteString(
					w,
					`{"id":"alice","karma":12,"about":"hi","created":1600000000,"submitted":[1]}`,
				)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		algoliaQueries = append(algoliaQueries, r.URL.Query())
		_, _ = io.WriteString(
			w,
			`{"hits":[{"objectID":"1"}],"nbHits":1,"page":0,"nbPages":1,"hitsPerPage":5}`,
		)
	})

	executor := NewHackerNewsExecutor()
	executor.client = server.Client()
	executor.firebaseURL, executor.algoliaURL = server.URL+"/v0", server.URL+"/api/v1"
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_top_stories"})
	if err != nil {
		t.Fatalf("top stories: %v", err)
	}
	if record := out.(map[string]any); record["count"] != 3 ||
		len(record["story_ids"].([]any)) != 3 {
		t.Fatalf("top stories = %#v", out)
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "hackernews.get_ask_stories",
			Input:    map[string]any{"print": "pretty"},
		},
	)
	if err != nil {
		t.Fatalf("ask stories: %v", err)
	}
	if _, exists := out.(map[string]any)["count"]; exists {
		t.Fatalf("ask stories = %#v, want no count", out)
	}
	if !strings.Contains(firebasePaths[1], "print=pretty") {
		t.Fatalf("ask stories query = %s", firebasePaths[1])
	}

	for _, action := range []string{"hackernews.get_best_stories", "hackernews.get_job_stories", "hackernews.get_new_stories", "hackernews.get_show_stories"} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "hackernews.get_item",
			Input:    map[string]any{"id": 1, "print": "pretty"},
		},
	)
	if err != nil || out.(map[string]any)["title"] != "Root" {
		t.Fatalf("get item: %#v %v", out, err)
	}
	if out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_item", Input: map[string]any{"id": 999}}); err != nil ||
		out != nil {
		t.Fatalf("missing item: %#v %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	if err != nil || out.(map[string]any)["max_item_id"] != 42.0 {
		t.Fatalf("max item id: %#v %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_updates"})
	if err != nil || len(out.(map[string]any)["profiles"].([]any)) != 1 {
		t.Fatalf("updates: %#v %v", out, err)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "hackernews.get_user", Input: map[string]any{"username": "alice"}},
	)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if user := out.(map[string]any); user["username"] != "alice" || user["karma"] != 12.0 ||
		user["about"] != "hi" {
		t.Fatalf("user = %#v", user)
	}
	if out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_user", Input: map[string]any{"username": "ghost"}}); err != nil ||
		out != nil {
		t.Fatalf("missing user: %#v %v", out, err)
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "hackernews.get_user_by_username",
			Input:    map[string]any{"username": "alice"},
		},
	)
	if err != nil || out.(map[string]any)["created"] != 1600000000.0 {
		t.Fatalf("user by username: %#v %v", out, err)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "hackernews.get_latest_posts",
			Input:    map[string]any{"page": 2, "size": 0, "tags": []any{"story", "author_alice"}},
		},
	)
	if err != nil || out.(map[string]any)["nbHits"] != 1.0 {
		t.Fatalf("latest posts: %#v %v", out, err)
	}
	if query := algoliaQueries[0]; query.Get("page") != "2" || query.Get("hitsPerPage") != "20" ||
		query.Get("tags") != "story,author_alice" ||
		query.Has("query") {
		t.Fatalf("latest posts query = %v", query)
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "hackernews.search_posts",
			Input:    map[string]any{"query": "owl", "page": 0, "size": 5},
		},
	)
	if err != nil {
		t.Fatalf("search posts: %v", err)
	}
	if query := algoliaQueries[1]; query.Get("query") != "owl" || query.Get("hitsPerPage") != "5" {
		t.Fatalf("search posts query = %v", query)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
			"item_id": "1", "max_depth": 1, "max_children": 1, "truncate_text": true,
		}},
	)
	if err != nil {
		t.Fatalf("item tree: %v", err)
	}
	tree := out.(map[string]any)
	if tree["found"] != true {
		t.Fatalf("tree = %#v", tree)
	}
	root := tree["item"].(map[string]any)
	children := root["children"].([]any)
	if len(children) != 1 || root["children_truncated"] != true ||
		root["total_children_count"] != 2 ||
		root["max_depth_reached"] != false ||
		root["children_shown"] != 1 {
		t.Fatalf("root = %#v", root)
	}
	child := children[0].(map[string]any)
	if child["max_depth_reached"] != true || len(child["children"].([]any)) != 0 ||
		child["total_children_count"] != 1 ||
		child["story_id"] != int64(1) {
		t.Fatalf("child = %#v", child)
	}
	if text := child["text"].(string); len(text) != 500 {
		t.Fatalf("text length = %d, want 500", len(text))
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
			"item_id": 2, "max_depth": 0, "max_children": 0, "truncate_text": false,
		}},
	)
	if err != nil {
		t.Fatalf("untruncated tree: %v", err)
	}
	if text := out.(map[string]any)["item"].(map[string]any)["text"].(string); len(text) != 600 {
		t.Fatalf("text length = %d, want 600", len(text))
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
			"item_id": 999, "max_depth": 2, "max_children": 10, "truncate_text": false,
		}},
	)
	if err != nil || out.(map[string]any)["found"] != false ||
		!strings.Contains(out.(map[string]any)["error_message"].(string), "999") {
		t.Fatalf("missing tree: %#v %v", out, err)
	}

	// Invalid input is rejected before any request.
	requests := len(firebasePaths) + len(algoliaQueries)
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"hackernews.get_item", map[string]any{"id": 0}},
		{"hackernews.get_item_with_id", map[string]any{"item_id": "abc"}},
		{"hackernews.get_item_with_id", map[string]any{"item_id": 1, "max_depth": 11}},
		{"hackernews.get_item_with_id", map[string]any{"item_id": 1, "max_children": 101}},
		{"hackernews.get_latest_posts", map[string]any{"page": -1}},
		{"hackernews.get_latest_posts", map[string]any{"size": 21}},
		{"hackernews.search_posts", map[string]any{}},
		{"hackernews.get_user", map[string]any{}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	if len(firebasePaths)+len(algoliaQueries) != requests {
		t.Fatalf("invalid input reached upstream")
	}

	// Upstream status mapping.
	forcedStatus, forcedBody = http.StatusTooManyRequests, `slow down`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	forcedStatus, forcedBody = http.StatusInternalServerError, `boom`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	forcedStatus, forcedBody = http.StatusUnauthorized, `unauthorized`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	forcedStatus, forcedBody = http.StatusOK, `not json`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.get_max_item_id"})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "hackernews.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHackerNewsTreeExpansionSharesNodeBudget(t *testing.T) {
	t.Parallel()
	requests := 0
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		rawID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v0/item/"), ".json")
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		kids := make([]string, 10)
		for i := range kids {
			kids[i] = strconv.FormatInt(id*10+int64(i)+1, 10)
		}
		_, _ = io.WriteString(
			w,
			`{"id":`+strconv.FormatInt(
				id,
				10,
			)+`,"type":"comment","kids":[`+strings.Join(
				kids,
				",",
			)+`]}`,
		)
	})

	executor := NewHackerNewsExecutor()
	executor.client, executor.firebaseURL = server.Client(), server.URL+"/v0"

	out, err := executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "hackernews.get_item_with_id", Input: map[string]any{
			"item_id": "1", "max_depth": 10, "max_children": 100,
		}},
	)
	if err != nil {
		t.Fatalf("item tree: %v", err)
	}
	tree, _ := out.(map[string]any)
	if tree["found"] != true {
		t.Fatalf("tree = %#v", out)
	}
	if requests > 1+hackernewsMaxTreeNodes {
		t.Fatalf("fetched %d items, want at most %d", requests, 1+hackernewsMaxTreeNodes)
	}
	if !hackernewsTreeTruncated(tree["item"].(map[string]any)) {
		t.Fatal("budget exhaustion did not set children_truncated")
	}
}

func hackernewsTreeTruncated(item map[string]any) bool {
	if item["children_truncated"] == true {
		return true
	}
	children, _ := item["children"].([]any)
	for _, child := range children {
		if hackernewsTreeTruncated(child.(map[string]any)) {
			return true
		}
	}

	return false
}
