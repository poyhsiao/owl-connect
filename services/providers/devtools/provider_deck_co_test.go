package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const deckCoTestCredentials = `{"apiKey":"deck-secret"}`

func newDeckCoTestExecutor(t *testing.T, handler http.HandlerFunc) *deckCoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDeckCoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDeckCoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantBody             map[string]string
		response             string
		wantField            string
	}{
		{"deck_co.test_api_key", http.MethodGet, "/test", nil, nil, nil, `{"environment":"live"}`, "environment"},
		{"deck_co.list_agents", http.MethodGet, "/agents", map[string]any{"limit": float64(5), "cursor": "c1"}, map[string]string{"limit": "5", "cursor": "c1"}, nil, `{"data":[{"id":"a1"}],"has_more":true,"next_cursor":"c2"}`, "agents"},
		{"deck_co.get_agent", http.MethodGet, "/agents/a1", map[string]any{"agent_id": "a1"}, nil, nil, `{"id":"a1"}`, "agent"},
		{"deck_co.list_sources", http.MethodGet, "/sources", nil, nil, nil, `{"data":[{"id":"s1"}]}`, "sources"},
		{"deck_co.get_source", http.MethodGet, "/sources/s1", map[string]any{"source_id": "s1"}, nil, nil, `{"id":"s1"}`, "source"},
		{"deck_co.create_source", http.MethodPost, "/sources", map[string]any{"website_url": "https://example.com", "name": "Site", "idempotencyKey": "k1"}, nil, map[string]string{"url": "https://example.com", "name": "Site"}, `{"id":"s1"}`, "source"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth, gotKey string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDeckCoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery, gotKey = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query(), r.Header.Get("Idempotency-Key")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: deckCoTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer deck-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q", key, gotQuery.Get(key))
				}
			}
			for key, value := range tc.wantBody {
				if key == "url" {
					website, _ := gotBody["website"].(map[string]any)
					if website["url"] != value {
						t.Errorf("body.website = %#v", gotBody)
					}
					continue
				}
				if gotBody[key] != value {
					t.Errorf("body[%q] = %#v", key, gotBody[key])
				}
			}
			if tc.action == "deck_co.create_source" {
				if gotKey != "k1" || gotBody["type"] != "website" {
					t.Errorf("idempotency key=%q body=%#v", gotKey, gotBody)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDeckCoCursorPagination(t *testing.T) {
	t.Parallel()

	var cursors []string
	executor := newDeckCoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		cursors = append(cursors, r.URL.Query().Get("cursor"))
		if len(cursors) == 1 {
			_, _ = io.WriteString(w, `{"data":[{"id":"a1"}],"has_more":true,"next_cursor":"c2"}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"a2"}],"has_more":false,"next_cursor":null}`)
	})
	first, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deck_co.list_agents", Credentials: deckCoTestCredentials,
	})
	if err != nil {
		t.Fatal(err)
	}
	page := first.(map[string]any)
	if page["hasMore"] != true || page["nextCursor"] != "c2" {
		t.Fatalf("first page = %#v", page)
	}
	if agents, ok := page["agents"].([]any); !ok || len(agents) != 1 || agents[0].(map[string]any)["id"] != "a1" {
		t.Fatalf("agents = %#v", page["agents"])
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "deck_co.list_agents",
		Input:       map[string]any{"cursor": page["nextCursor"]},
		Credentials: deckCoTestCredentials,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cursors) != 2 || cursors[1] != "c2" {
		t.Errorf("cursors = %v, want [\"\" c2]", cursors)
	}
}

func TestDeckCoLimitValidation(t *testing.T) {
	t.Parallel()

	executor := newDeckCoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid limit should not reach upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deck_co.list_agents", Input: map[string]any{"limit": "many"}, Credentials: deckCoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
}

func TestDeckCoErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDeckCoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"errors":[{"message":"denied deck-secret"}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deck_co.create_source", Credentials: deckCoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deck_co.test_api_key", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deck_co.unknown", Credentials: deckCoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deck_co.test_api_key", Credentials: deckCoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "deck-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
