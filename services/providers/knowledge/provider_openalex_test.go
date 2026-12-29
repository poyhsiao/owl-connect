package knowledge

import (
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openalexCredentials = `{"apiKey":"oalex-secret"}`

func newOpenalexTestExecutor(t *testing.T, handler http.HandlerFunc) *openalexExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenalexExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpenalexActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{
			"openalex.list_entities",
			map[string]any{"entity": "authors", "search": "Ada", "perPage": 2, "select": []any{"id", "display_name"}},
			"/authors", "api_key=oalex-secret&per-page=2&search=Ada&select=id%2Cdisplay_name",
			`{"meta":{"count":1},"results":[{"id":"https://openalex.org/A1","display_name":"Ada"}]}`,
		},
		{
			"openalex.list_works",
			map[string]any{"filter": "publication_year:2024", "page": 1, "groupBy": "type"},
			"/works", "api_key=oalex-secret&filter=publication_year%3A2024&group_by=type&page=1",
			`{"meta":{"count":1},"results":[{"id":"W1","title":"Paper","publication_year":2024}],"group_by":[{"key":"article","count":1}]}`,
		},
		{
			"openalex.get_entity",
			map[string]any{"entity": "institutions", "id": "https://openalex.org/I123"},
			"/institutions/I123", "api_key=oalex-secret",
			`{"id":"https://openalex.org/I123","display_name":"MIT"}`,
		},
		{
			"openalex.get_work",
			map[string]any{"id": "W42"},
			"/works/W42", "api_key=oalex-secret",
			`{"id":"https://openalex.org/W42","title":"Study","doi":"https://doi.org/10.1/x"}`,
		},
		{
			"openalex.autocomplete",
			map[string]any{"search": "Ada", "entity": "authors", "perPage": 5},
			"/autocomplete", "api_key=oalex-secret&filter=entity_type%3Aauthors&per-page=5&search=Ada",
			`{"meta":{},"results":[{"id":"A1","display_name":"Ada","entity_type":"author"}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newOpenalexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openalexCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %v", out)
			}
			switch tc.action {
			case "openalex.get_entity":
				if entity, ok := record["entity"].(map[string]any); !ok || entity["openalexId"] == nil {
					t.Fatalf("invalid get_entity output: %v", record)
				}
			case "openalex.get_work":
				if work, ok := record["work"].(map[string]any); !ok || work["openalexId"] != "W42" {
					t.Fatalf("invalid get_work output: %v", record)
				}
			default:
				if _, ok := record["raw"]; ok {
					t.Fatalf("unexpected raw passthrough: %v", record)
				}
			}
		})
	}
}

func TestOpenalexValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenalexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"oalex-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"openalex.list_entities", map[string]any{"entity": "unknown"}},
		{"openalex.get_entity", map[string]any{"entity": "works"}},
		{"openalex.get_work", map[string]any{}},
		{"openalex.autocomplete", map[string]any{}},
		{"openalex.autocomplete", map[string]any{"search": "Ada", "entity": "invalid"}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: openalexCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "openalex.list_works", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openalex.list_works", Credentials: openalexCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "oalex-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openalex.unknown", Credentials: openalexCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenalexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openalex.list_works", Credentials: openalexCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
