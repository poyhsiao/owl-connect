package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const consensusTestCredentials = `{"apiKey":"test-key"}`

func newConsensusTestExecutor(t *testing.T, handler http.HandlerFunc) *consensusExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewConsensusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestConsensusSearchPapers(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	executor := newConsensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("x-api-key"), r.URL.Query()
		if r.URL.Path != "/v1/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"results":[{"title":"A paper"}],"page":0,"page_size":2,"is_end":false,"next_page":1}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "consensus.search_papers",
		Input: map[string]any{
			"query":       "sleep and memory",
			"year_min":    float64(2010),
			"year_max":    float64(2024),
			"month_min":   float64(1),
			"page_size":   float64(2),
			"open_access": true,
			"study_types": []any{"rct", "meta-analysis"},
		},
		Credentials: consensusTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_papers: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
	for name, want := range map[string]string{
		"query":       "sleep and memory",
		"year_min":    "2010",
		"year_max":    "2024",
		"month_min":   "1",
		"page_size":   "2",
		"open_access": "true",
		"study_types": "rct,meta-analysis",
	} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	payload := out.(map[string]any)
	if payload["page"] != 0 || payload["page_size"] != 2 || payload["is_end"] != false || payload["next_page"] != 1 {
		t.Fatalf("payload = %#v", payload)
	}
	if results, ok := payload["results"].([]any); !ok || len(results) != 1 {
		t.Fatalf("results = %#v", payload["results"])
	}
}

func TestConsensusInputValidation(t *testing.T) {
	t.Parallel()

	executor := newConsensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"year range", map[string]any{"query": "x", "year_min": float64(2025), "year_max": float64(2020)}},
		{"duration range", map[string]any{"query": "x", "duration_min": float64(5), "duration_max": float64(1)}},
		{"sjr range", map[string]any{"query": "x", "sjr_min": float64(4), "sjr_max": float64(1)}},
		{"month without year", map[string]any{"query": "x", "month_min": float64(3)}},
		{"non-integer year", map[string]any{"query": "x", "year_min": 1.5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "consensus.search_papers",
				Input:       test.input,
				Credentials: consensusTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestConsensusMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `not json`},
		{"empty body", ``},
		{"missing results", `{"page":0,"page_size":1,"is_end":true,"next_page":null}`},
		{"page not integer", `{"results":[],"page":0.5,"page_size":1,"is_end":true}`},
		{"is_end not boolean", `{"results":[],"page":0,"page_size":1,"is_end":"yes"}`},
		{"invalid next page", `{"results":[],"page":0,"page_size":1,"is_end":false,"next_page":"1"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newConsensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "consensus.search_papers",
				Input:       map[string]any{"query": "x"},
				Credentials: consensusTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestConsensusUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"detail":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"detail":"bad key"}`, "provider_error", 502},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newConsensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "consensus.search_papers",
				Input:       map[string]any{"query": "x"},
				Credentials: consensusTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestConsensusCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newConsensusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "consensus.search_papers",
			Input:       map[string]any{"query": "x"},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestConsensusUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewConsensusExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "consensus.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
