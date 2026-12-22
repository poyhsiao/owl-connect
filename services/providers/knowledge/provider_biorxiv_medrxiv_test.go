package knowledge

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

func TestBiorxivMedrxivExecutorActions(t *testing.T) {
	t.Parallel()
	var paths []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case strings.HasPrefix(r.URL.Path, "/details/biorxiv/10.1101/"):
			_, _ = io.WriteString(
				w,
				`{"messages":[{"status":"ok"}],"collection":[{"doi":"10.1101/339747","title":"One","date":"2024-01-01","version":"1"}]}`,
			)
		case strings.HasPrefix(r.URL.Path, "/details/biorxiv/"):
			_, _ = io.WriteString(
				w,
				`{"messages":[{"status":"ok","cursor":0,"count":2,"total":5}],"collection":[{},{}]}`,
			)
		case strings.HasPrefix(r.URL.Path, "/pub/"):
			_, _ = io.WriteString(
				w,
				`{"messages":[{"status":"ok","cursor":3,"count":"1","total":"9"}],"collection":[{"biorxiv_doi":"10.1101/1"}]}`,
			)
		case strings.HasPrefix(r.URL.Path, "/publisher/"):
			_, _ = io.WriteString(
				w,
				`{"messages":[{"status":"no articles found"}],"collection":[]}`,
			)
		case r.URL.Path == "/sum/m/json":
			_, _ = io.WriteString(
				w,
				`{"messages":[{"status":"ok"}],"sum":[{"month":"2024-01","count":2}]}`,
			)
		case r.URL.Path == "/usage/y/medrxiv/json":
			_, _ = io.WriteString(
				w,
				`{"messages":[{"status":"ok"}],"usage":[{"year":"2024","count":3}]}`,
			)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewBiorxivMedrxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.list_preprints",
		Input: map[string]any{
			"server":    "biorxiv",
			"startDate": "2024-01-01",
			"endDate":   "2024-01-31",
			"cursor":    2,
			"category":  "genomics",
		},
	})
	if err != nil {
		t.Fatalf("list preprints: %v", err)
	}
	page := out.(map[string]any)
	if page["cursor"] != 0 || page["count"] != 2 || page["total"] != 5 ||
		len(page["preprints"].([]any)) != 2 {
		t.Fatalf("page = %#v", page)
	}
	if paths[0] != "/details/biorxiv/2024-01-01/2024-01-31/2/json?category=genomics" {
		t.Fatalf("path = %s", paths[0])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_preprint",
		Input:    map[string]any{"server": "biorxiv", "doi": "10.1101/339747"},
	})
	if err != nil {
		t.Fatalf("get preprint: %v", err)
	}
	if out.(map[string]any)["found"] != true ||
		len(out.(map[string]any)["preprints"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if paths[1] != "/details/biorxiv/10.1101/339747/na/json?" {
		t.Fatalf("path = %s", paths[1])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.list_published_articles",
		Input:    map[string]any{"startDate": "2024-01-01", "endDate": "2024-01-31", "cursor": 4},
	})
	if err != nil {
		t.Fatalf("published: %v", err)
	}
	page = out.(map[string]any)
	if page["cursor"] != 3 || page["count"] != 1 || page["total"] != 9 ||
		len(page["publications"].([]any)) != 1 {
		t.Fatalf("page = %#v", page)
	}
	if paths[2] != "/pub/2024-01-01/2024-01-31/4/json?" {
		t.Fatalf("path = %s", paths[2])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.list_publisher_articles",
		Input: map[string]any{
			"startDate":       "2024-01-01",
			"endDate":         "2024-01-31",
			"publisherPrefix": "10.15252",
		},
	})
	if err != nil {
		t.Fatalf("publisher: %v", err)
	}
	if len(out.(map[string]any)["publications"].([]any)) != 0 {
		t.Fatalf("out = %#v", out)
	}
	if paths[3] != "/publisher/10.15252/2024-01-01/2024-01-31/0?" {
		t.Fatalf("path = %s", paths[3])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_content_statistics",
		Input:    map[string]any{"interval": "monthly"},
	})
	if err != nil {
		t.Fatalf("content statistics: %v", err)
	}
	if rows := out.(map[string]any)["statistics"].([]any); len(rows) != 1 ||
		rows[0].(map[string]any)["month"] != "2024-01" {
		t.Fatalf("rows = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_usage_statistics",
		Input:    map[string]any{"server": "medrxiv", "interval": "yearly"},
	})
	if err != nil {
		t.Fatalf("usage statistics: %v", err)
	}
	if rows := out.(map[string]any)["statistics"].([]any); len(rows) != 1 ||
		rows[0].(map[string]any)["year"] != "2024" {
		t.Fatalf("rows = %#v", out)
	}
	if paths[5] != "/usage/y/medrxiv/json?" {
		t.Fatalf("path = %s", paths[5])
	}
}

func TestBiorxivMedrxivExecutorErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{"messages":[{"status":"ok"}],"collection":[]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewBiorxivMedrxivExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	list := func(input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{ActionID: "biorxiv_medrxiv.list_preprints", Input: input},
		)
		return err
	}
	valid := map[string]any{"server": "biorxiv", "startDate": "2024-01-01", "endDate": "2024-01-31"}

	_, err := executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "biorxiv_medrxiv.unknown"},
	)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	providertest.AssertRuntimeCode(
		t,
		list(map[string]any{"server": "arxiv", "startDate": "2024-01-01", "endDate": "2024-01-31"}),
		"invalid_input",
	)
	providertest.AssertRuntimeCode(
		t,
		list(map[string]any{"server": "biorxiv", "startDate": "..", "endDate": "2024-01-31"}),
		"invalid_input",
	)
	providertest.AssertRuntimeCode(
		t,
		list(
			map[string]any{
				"server":    "biorxiv",
				"startDate": "2024-01-01",
				"endDate":   "2024-01-31",
				"cursor":    -1,
			},
		),
		"invalid_input",
	)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_preprint",
		Input:    map[string]any{"server": "biorxiv", "doi": "no-slash"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status, body = http.StatusTooManyRequests, `{"messages":[{"status":"error"}]}`
	providertest.AssertRuntimeCode(t, list(valid), "rate_limited")

	status, body = http.StatusInternalServerError, `{"messages":[{"status":"error"}]}`
	providertest.AssertRuntimeCode(t, list(valid), "provider_error")

	status, body = http.StatusOK, `{"messages":[{"status":"invalid date"}]}`
	err = list(valid)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadRequest {
		t.Fatalf("message status mapped to %#v", err)
	}

	status, body = http.StatusOK, `{"messages":[{"status":"ok"}],"other":{}}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "biorxiv_medrxiv.get_content_statistics",
		Input:    map[string]any{"interval": "monthly"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
