package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestLacunaExecutorSearchAndValidation(t *testing.T) {
	t.Parallel()
	var query url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(
			w,
			`{"query":"graph nets","type_filter":"paper","total_results":1,"results":[{"type":"paper","id":"art_1","score":1.5,"url":"/paper/art_1"}]}`,
		)
	})

	executor := NewLacunaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.sleep = func(context.Context, time.Duration) error { return nil }

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lacuna.search",
		Input: map[string]any{
			"query":          " graph nets ",
			"searchType":     "papers",
			"limit":          5,
			"offset":         2,
			"dateFrom":       "2020-02",
			"dateTo":         "2020-03-01",
			"venue":          "NeurIPS",
			"sort":           "year_desc",
			"rankingProfile": "bm25",
			"fields":         "title^2",
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for name, want := range map[string]string{
		"q": "graph nets", "type": "paper", "limit": "5", "offset": "2",
		"sort": "year_desc", "ranking_profile": "bm25_title_abstract",
		"date_from": "2020-02", "date_to": "2020-03-01", "venue": "NeurIPS", "fields": "title^2",
	} {
		if got := query.Get(name); got != want {
			t.Fatalf("query %s = %q, want %q (all: %v)", name, got, want, query)
		}
	}
	results := out.(map[string]any)["results"].([]any)
	if item := results[0].(map[string]any); item["url"] != server.URL+"/paper/art_1" {
		t.Fatalf("result = %#v", item)
	}

	for name, input := range map[string]map[string]any{
		"missing query":       {},
		"unknown search type": {"query": "x", "searchType": "misplaced"},
		"limit out of range":  {"query": "x", "limit": 51},
		"offset below zero":   {"query": "x", "offset": -1},
		"bad date":            {"query": "x", "dateFrom": "2020-13"},
		"reversed date range": {"query": "x", "dateFrom": "2021", "dateTo": "2020"},
		"semantic with fields": {
			"query": "x", "rankingProfile": "semantic", "fields": "title",
		},
		"semantic with sort": {
			"query": "x", "rankingProfile": "semantic", "sort": "year_asc",
		},
		"bm25 on authors": {
			"query": "x", "searchType": "author", "rankingProfile": "bm25",
		},
		"unknown field": {
			"query": "x", "fields": "bogus",
		},
		"field absent from type": {
			"query": "x", "searchType": "author", "fields": "abstract",
		},
		"field weight out of range": {
			"query": "x", "fields": "title^101",
		},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "lacuna.search", Input: input}); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestLacunaExecutorRoutesEveryAction(t *testing.T) {
	t.Parallel()
	type recorded struct {
		path  string
		query url.Values
	}
	var requests []recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, recorded{path: r.URL.Path, query: r.URL.Query()})
		if strings.HasPrefix(r.URL.Path, "/api/v1/context/paper/") {
			_, _ = io.WriteString(
				w,
				`{"type":"paper","id":"art_ABC-1","url":"/paper/art_ABC-1","summary_markdown":"read /paper/art_ABC-1. but not https://arxiv.org/pdf/1234"}`,
			)
			return
		}
		_, _ = io.WriteString(w, `{"type":"entity","id":"x","url":"/cluster/x"}`)
	})

	executor := NewLacunaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.sleep = func(context.Context, time.Duration) error { return nil }
	ctx := context.Background()
	last := func() recorded { return requests[len(requests)-1] }

	out, err := executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "lacuna.get_paper", Input: map[string]any{
			"paperIdOrUrl": server.URL + "/paper/example/art_ABC-1",
			"figureLimit":  3,
		}},
	)
	if err != nil {
		t.Fatalf("get_paper: %v", err)
	}
	paper := out.(map[string]any)
	if paper["artifact_id"] != "art_ABC-1" {
		t.Fatalf("paper = %#v", paper)
	}
	if paper["url"] != server.URL+"/paper/art_ABC-1" {
		t.Fatalf("url = %#v", paper["url"])
	}
	if paper["summary_markdown"] != "read "+server.URL+"/paper/art_ABC-1. but not https://arxiv.org/pdf/1234" {
		t.Fatalf("markdown = %#v", paper["summary_markdown"])
	}
	if req := last(); req.path != "/api/v1/context/paper/art_ABC-1" ||
		req.query.Get("view") != "compact" ||
		req.query.Get("figure_limit") != "3" {
		t.Fatalf("paper request = %+v", req)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "lacuna.get_paper", Input: map[string]any{
		"paperIdOrUrl": "art_ABC-1", "view": "full",
	}}); err != nil {
		t.Fatalf("get_paper full: %v", err)
	}
	if req := last(); req.path != "/api/v1/papers/art_ABC-1" || len(req.query) != 0 {
		t.Fatalf("paper full request = %+v", req)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "lacuna.get_paper", Input: map[string]any{
		"paperIdOrUrl": "art_ABC-1", "view": "figures",
	}}); err != nil {
		t.Fatalf("get_paper figures: %v", err)
	}
	if req := last(); req.path != "/api/v1/papers/art_ABC-1/figures" {
		t.Fatalf("paper figures request = %+v", req)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "lacuna.get_direction", Input: map[string]any{
			"directionIdOrUrl": server.URL + "/direction/example/91", "view": "full",
		}},
	)
	if err != nil {
		t.Fatalf("get_direction: %v", err)
	}
	if out.(map[string]any)["cluster_id"] != 91 {
		t.Fatalf("direction = %#v", out)
	}
	if req := last(); req.path != "/api/v1/clusters/91" || len(req.query) != 0 {
		t.Fatalf("direction request = %+v", req)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "lacuna.get_direction", Input: map[string]any{
		"directionIdOrUrl": 91,
	}}); err != nil {
		t.Fatalf("get_direction context: %v", err)
	}
	if req := last(); req.path != "/api/v1/context/direction/91" ||
		req.query.Get("view") != "compact" {
		t.Fatalf("direction context request = %+v", req)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "lacuna.get_direction_papers", Input: map[string]any{
		"directionIdOrUrl": server.URL + "/cluster/example-91/md", "page": 2, "limit": 50, "view": "full",
	}}); err != nil {
		t.Fatalf("get_direction_papers: %v", err)
	}
	if req := last(); req.path != "/api/v1/clusters/91/papers" || req.query.Get("page") != "2" ||
		req.query.Get("limit") != "50" ||
		req.query.Get("view") != "complete" {
		t.Fatalf("direction papers request = %+v", req)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "lacuna.get_author_context", Input: map[string]any{
			"authorIdOrUrl": server.URL + "/author/example/aut_example", "view": "full", "includeNeighbors": true,
		}},
	)
	if err != nil {
		t.Fatalf("get_author_context: %v", err)
	}
	if out.(map[string]any)["author_id"] != "aut_example" {
		t.Fatalf("author = %#v", out)
	}
	if req := last(); req.path != "/api/v1/context/author/aut_example" ||
		req.query.Get("include_neighbors") != "true" ||
		req.query.Has("view") {
		t.Fatalf("author request = %+v", req)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "lacuna.get_hypothesis", Input: map[string]any{
			"hypothesisIdOrUrl": server.URL + "/hypothesis/slug-DB4199B6B8055F3E/md", "view": "full",
		}},
	)
	if err != nil {
		t.Fatalf("get_hypothesis: %v", err)
	}
	if out.(map[string]any)["hypothesis_id"] != "db4199b6b8055f3e" {
		t.Fatalf("hypothesis = %#v", out)
	}
	if req := last(); req.path != "/api/v1/hypotheses/db4199b6b8055f3e" {
		t.Fatalf("hypothesis request = %+v", req)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "lacuna.unknown"}); err == nil {
		t.Fatal("unknown action: expected an error")
	} else {
		providertest.AssertRuntimeCode(t, err, "action_not_found")
	}

	for name, request := range map[string]contract.ExecuteRequest{
		"foreign origin": {ActionID: "lacuna.get_paper", Input: map[string]any{"paperIdOrUrl": "https://example.com/paper/art_1"}},
		"missing id":     {ActionID: "lacuna.get_paper", Input: map[string]any{"paperIdOrUrl": server.URL + "/paper/example"}},
		"bad view":       {ActionID: "lacuna.get_hypothesis", Input: map[string]any{"hypothesisIdOrUrl": "db4199b6b8055f3e", "view": "bogus"}},
		"dotdot author":  {ActionID: "lacuna.get_author_context", Input: map[string]any{"authorIdOrUrl": ".."}},
	} {
		if _, err := executor.Execute(ctx, request); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestLacunaExecutorRetriesAndMapsErrors(t *testing.T) {
	t.Parallel()
	type reply struct {
		status     int
		retryAfter string
		body       string
	}
	replies := []reply{
		{status: http.StatusTooManyRequests, retryAfter: "0", body: `{"detail":"slow down"}`},
		{status: http.StatusBadGateway, body: `gateway`},
		{status: http.StatusOK, body: `{"value":1}`},
	}
	var attempts int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		reply := replies[min(attempts, len(replies)-1)]
		attempts++
		if reply.retryAfter != "" {
			w.Header().Set("Retry-After", reply.retryAfter)
		}
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	})

	executor := NewLacunaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	var delays []time.Duration
	executor.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}

	out, err := executor.Execute(
		context.Background(),
		contract.ExecuteRequest{
			ActionID: "lacuna.get_direction",
			Input:    map[string]any{"directionIdOrUrl": 91},
		},
	)
	if err != nil {
		t.Fatalf("retried request: %v", err)
	}
	if attempts != 3 || len(delays) != 2 || delays[0] != 0 || delays[1] != time.Second {
		t.Fatalf("attempts = %d, delays = %v", attempts, delays)
	}
	if out.(map[string]any)["value"] != 1.0 {
		t.Fatalf("out = %#v", out)
	}

	execute := func() error {
		_, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{
				ActionID: "lacuna.get_direction",
				Input:    map[string]any{"directionIdOrUrl": 91},
			},
		)
		return err
	}

	replies = []reply{{status: http.StatusInternalServerError, body: `{"detail":"boom"}`}}
	attempts = 0
	err = execute()
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway ||
		runtimeError.Message != "boom" {
		t.Fatalf("500 error = %v", err)
	}
	if attempts != 1 {
		t.Fatalf("500 attempts = %d", attempts)
	}

	replies = []reply{{status: http.StatusUnauthorized, body: `{"message":"unauthorized"}`}}
	attempts = 0
	err = execute()
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway ||
		runtimeError.Message != "unauthorized" {
		t.Fatalf("401 error = %v", err)
	}
	if attempts != 1 {
		t.Fatalf("401 attempts = %d", attempts)
	}

	replies = []reply{
		{status: http.StatusTooManyRequests, retryAfter: "1", body: `{"detail":"slow"}`},
	}
	err = execute()
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	replies = []reply{{status: http.StatusBadGateway, body: `<html>bad gateway</html>`}}
	err = execute()
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Message != "<html>bad gateway</html>" {
		t.Fatalf("gateway error = %v", err)
	}

	for name, body := range map[string]string{"non-object": `[]`, "empty": ``} {
		replies = []reply{{status: http.StatusOK, body: body}}
		if err := execute(); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else {
			providertest.AssertRuntimeCode(t, err, "provider_error")
		}
	}
}
