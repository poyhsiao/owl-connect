package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestDataCiteExecutorJSONAPIAndAPIKey(t *testing.T) {
	t.Parallel()
	type dataCiteCall struct {
		path          string
		escapedPath   string
		query         url.Values
		accept        string
		authorization string
	}
	var calls []dataCiteCall
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, dataCiteCall{
			path:          r.URL.Path,
			escapedPath:   r.URL.EscapedPath(),
			query:         r.URL.Query(),
			accept:        r.Header.Get("accept"),
			authorization: r.Header.Get("authorization"),
		})

		switch r.URL.Path {
		case "/dois/10.14454/qdd3-ps68":
			_, _ = io.WriteString(w, `{"data":{"id":"10.14454/qdd3-ps68","type":"dois","attributes":{"titles":[]}}}`)
		case "/dois":
			_, _ = io.WriteString(
				w,
				`{"data":[{"id":"10.14454/qdd3-ps68","type":"dois","attributes":{}}],"meta":{"total":1},"links":{"next":"cursor"}}`,
			)
		case "/dois/unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"errors":[{"title":"Unauthorized","detail":"bad API key"}]}`)
		case "/dois/limited":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"errors":[{"title":"Too Many Requests"}]}`)
		case "/dois/malformed":
			_, _ = io.WriteString(w, `not json`)
		default:
			http.NotFound(w, r)
		}
	})

	executor := NewDataCiteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "datacite.get_doi",
		Input:    map[string]any{"doi": "https://doi.org/10.14454/qdd3-ps68", "affiliation": true},
	})
	if err != nil {
		t.Fatalf("get_doi: %v", err)
	}
	if out.(map[string]any)["data"].(map[string]any)["id"] != "10.14454/qdd3-ps68" {
		t.Fatalf("get_doi out = %#v", out)
	}
	last := calls[len(calls)-1]
	if last.escapedPath != "/dois/10.14454%2Fqdd3-ps68" || last.query.Get("affiliation") != "true" ||
		last.query.Has("publisher") {
		t.Fatalf("get_doi call = %#v", last)
	}
	if last.accept != "application/vnd.api+json" || last.authorization != "" {
		t.Fatalf("get_doi headers = %#v", last)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "datacite.list_dois",
		Input: map[string]any{
			"query":           "titles.title:climate",
			"states":          []any{"draft", "findable"},
			"resourceTypeIds": []any{"dataset"},
			"hasCitations":    float64(3),
			"detail":          true,
			"pageSize":        float64(50),
			"pageCursor":      "cursor-1",
		},
	})
	if err != nil {
		t.Fatalf("list_dois: %v", err)
	}
	if out.(map[string]any)["meta"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("list_dois out = %#v", out)
	}
	last = calls[len(calls)-1]
	wantQuery := map[string]string{
		"query":            "titles.title:climate",
		"state":            "draft,findable",
		"resource-type-id": "dataset",
		"has-citations":    "3",
		"detail":           "true",
		"page[size]":       "50",
		"page[cursor]":     "cursor-1",
	}
	for name, want := range wantQuery {
		if got := last.query.Get(name); got != want {
			t.Fatalf("list_dois query[%s] = %q, want %q", name, got, want)
		}
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "datacite.get_doi",
		Input:       map[string]any{"doi": "10.14454/qdd3-ps68"},
		Credentials: `{"apiKey":"DC.secret"}`,
	})
	if err != nil {
		t.Fatalf("get_doi with api key: %v", err)
	}
	if got := calls[len(calls)-1].authorization; got != "Basic REMuc2VjcmV0Og==" {
		t.Fatalf("authorization = %q", got)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "  "}})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "datacite.missing", Input: map[string]any{}})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "10.1/x"}, Credentials: "not json"},
	)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "unauthorized"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway ||
		!strings.Contains(runtimeError.Message, "bad API key") {
		t.Fatalf("401 error = %#v", err)
	}

	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "limited"}},
	)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "datacite.get_doi", Input: map[string]any{"doi": "malformed"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
