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

func TestOpenfdaExecutorSearchAndCount(t *testing.T) {
	t.Parallel()
	var paths []string
	var queries []url.Values
	body := `{"meta":{"disclaimer":"Informational","terms":"https://terms","license":"https://license","last_updated":"2024-01-02","results":{"skip":1,"limit":2,"total":10}},"results":[{"id":"a"},{"id":"b"}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.Query())
		_, _ = io.WriteString(w, body)
	})

	executor := NewOpenfdaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "openfda.search_drug_records",
		Credentials: `{"apiKey":"secret"}`,
		Input: map[string]any{
			"dataset": "event",
			"search":  "openfda.brand_name:Advil",
			"sort":    "receivedate:desc",
			"limit":   2,
			"skip":    1,
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	record := out.(map[string]any)
	meta := record["meta"].(map[string]any)
	if meta["lastUpdated"] != "2024-01-02" || meta["skip"] != 1 || meta["limit"] != 2 ||
		meta["total"] != 10 {
		t.Fatalf("meta = %#v", meta)
	}
	if meta["disclaimer"] != "Informational" || meta["terms"] != "https://terms" ||
		meta["license"] != "https://license" {
		t.Fatalf("meta = %#v", meta)
	}
	if raw, ok := meta["raw"].(map[string]any); !ok || raw["last_updated"] != "2024-01-02" {
		t.Fatalf("meta raw = %#v", meta["raw"])
	}
	if records := record["records"].([]any); len(records) != 2 ||
		records[0].(map[string]any)["id"] != "a" {
		t.Fatalf("records = %#v", record["records"])
	}
	if paths[0] != "/drug/event.json" {
		t.Fatalf("path = %s", paths[0])
	}
	query := queries[0]
	if query.Get("search") != "openfda.brand_name:Advil" || query.Get("sort") != "receivedate:desc" ||
		query.Get("limit") != "2" || query.Get("skip") != "1" ||
		query.Get("api_key") != "secret" {
		t.Fatalf("query = %v", query)
	}

	body = `{"meta":{},"results":[{"term":"headache","count":7}]}`
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "openfda.count_drug_values",
		Input: map[string]any{
			"dataset": "label",
			"field":   "patient.reaction.reactionmeddrapt.exact",
			"search":  "receivedate:[20240101 TO 20241231]",
			"limit":   5,
		},
	})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	counts := out.(map[string]any)["counts"].([]any)
	if len(counts) != 1 || counts[0].(map[string]any)["term"] != "headache" ||
		counts[0].(map[string]any)["count"] != 7 {
		t.Fatalf("counts = %#v", counts)
	}
	meta = out.(map[string]any)["meta"].(map[string]any)
	if meta["disclaimer"] != nil || meta["lastUpdated"] != nil || meta["skip"] != nil ||
		meta["total"] != nil {
		t.Fatalf("empty meta = %#v", meta)
	}
	query = queries[1]
	if query.Get("count") != "patient.reaction.reactionmeddrapt.exact" ||
		query.Get("limit") != "5" ||
		query.Get("api_key") != "" {
		t.Fatalf("query = %v", query)
	}
}

func TestOpenfdaExecutorErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{"error":{"message":"No matches found!"}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewOpenfdaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	search := func(input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(
			context.Background(),
			contract.ExecuteRequest{ActionID: "openfda.search_drug_records", Input: input},
		)
		return err
	}

	status, body = http.StatusTooManyRequests, `{"error":{"message":"Too many requests"}}`
	providertest.AssertRuntimeCode(t, search(map[string]any{"dataset": "event"}), "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":{"message":"Invalid API key"}}`
	err := search(map[string]any{"dataset": "event"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway {
		t.Fatalf("401 mapped to %#v", err)
	}

	status, body = http.StatusNotFound, `{"error":{"message":"No matches found!"}}`
	err = search(map[string]any{"dataset": "event"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadRequest {
		t.Fatalf("404 mapped to %#v", err)
	}

	status, body = http.StatusInternalServerError, `{"message":"upstream exploded"}`
	providertest.AssertRuntimeCode(t, search(map[string]any{"dataset": "event"}), "provider_error")

	status, body = http.StatusOK, `{"results":{}}`
	providertest.AssertRuntimeCode(t, search(map[string]any{"dataset": "event"}), "provider_error")

	status, body = http.StatusOK, `{"results":[{"term":"x","count":"many"}]}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "openfda.count_drug_values",
		Input:    map[string]any{"dataset": "event", "field": "term"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "openfda.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	providertest.AssertRuntimeCode(t, search(map[string]any{"dataset": "unknown"}), "invalid_input")
	providertest.AssertRuntimeCode(t, search(map[string]any{"dataset": "event", "limit": 100}), "invalid_input")
	providertest.AssertRuntimeCode(t, search(map[string]any{"dataset": "event", "skip": -1}), "invalid_input")
	providertest.AssertRuntimeCode(
		t,
		search(map[string]any{"dataset": "event", "skip": 25999, "limit": 99}),
		"invalid_input",
	)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "openfda.search_drug_records",
		Credentials: `not-json`,
		Input:       map[string]any{"dataset": "event"},
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	closed := providertest.NewProviderTestServer(t, func(http.ResponseWriter, *http.Request) {})
	closedURL := closed.URL
	closed.Close()
	executor.baseURL = closedURL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "openfda.search_drug_records",
		Credentials: `{"apiKey":"transport-secret"}`,
		Input:       map[string]any{"dataset": "event"},
	})
	if err == nil || strings.Contains(err.Error(), "transport-secret") ||
		!strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("transport error leaked the key: %v", err)
	}
}
