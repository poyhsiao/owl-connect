package marketing

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func crunchbaseTestExecutor(t *testing.T, handler http.HandlerFunc) *crunchbaseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCrunchbaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func crunchbaseExecute(executor *crunchbaseExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCrunchbaseExecutorReads(t *testing.T) {
	t.Parallel()
	var requests []string
	var apiKey string
	executor := crunchbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		apiKey = r.Header.Get("X-cb-user-key")
		_, _ = io.WriteString(w, `{"entities":[],"count":0}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := crunchbaseExecute(executor, "crunchbase.autocomplete_entities", map[string]any{
		"query": "acme", "collectionIds": []any{"organizations"}, "limit": float64(5),
	}, credentials)
	if err != nil {
		t.Fatalf("autocomplete: %v", err)
	}
	if _, ok := out.(map[string]any)["entities"]; !ok {
		t.Fatalf("output = %#v", out)
	}
	if _, err := crunchbaseExecute(executor, "crunchbase.get_organization", map[string]any{
		"entityId": "org-1", "fieldIds": []any{"name"}, "cardIds": []any{"ipos"},
	}, credentials); err != nil {
		t.Fatalf("get_organization: %v", err)
	}
	if _, err := crunchbaseExecute(executor, "crunchbase.get_acquisition", map[string]any{"entityId": "acq-1"}, credentials); err != nil {
		t.Fatalf("get_acquisition: %v", err)
	}
	if apiKey != "secret" {
		t.Fatalf("apiKey = %q", apiKey)
	}
	want := "GET /data/autocompletes?collection_ids=organizations&limit=5&query=acme," +
		"GET /data/entities/organizations/org-1?card_ids=ipos&field_ids=name," +
		"GET /data/entities/acquisitions/acq-1"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCrunchbaseExecutorSearchesAndCards(t *testing.T) {
	t.Parallel()
	var requests []string
	var body string
	executor := crunchbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		if strings.Contains(r.URL.Path, "/cards/") {
			card := r.URL.Path[strings.LastIndex(r.URL.Path, "/cards/")+len("/cards/"):]
			_, _ = fmt.Fprintf(w, `{"cards":{%q:[{"value":1}]}}`, card)
			return
		}
		_, _ = io.WriteString(w, `{"count":1,"entities":[{"uuid":"e1"}]}`)
	})
	credentials := `{"apiKey":"secret"}`

	if _, err := crunchbaseExecute(executor, "crunchbase.search_organizations", map[string]any{
		"limit": float64(10), "afterId": "cursor",
	}, credentials); err != nil {
		t.Fatalf("search_organizations: %v", err)
	}
	if body != `{"after_id":"cursor","limit":10}` {
		t.Fatalf("body = %s", body)
	}
	if _, err := crunchbaseExecute(executor, "crunchbase.search_acquisitions", map[string]any{
		"query": []any{map[string]any{"type": "primary_name", "value": "acme"}},
	}, credentials); err != nil {
		t.Fatalf("search_acquisitions: %v", err)
	}
	if _, err := crunchbaseExecute(executor, "crunchbase.get_organization_acquisitions", map[string]any{
		"organizationId": "org-1", "relationship": "acquiree",
	}, credentials); err != nil {
		t.Fatalf("acquisitions: %v", err)
	}
	out, err := crunchbaseExecute(executor, "crunchbase.get_organization_ipos", map[string]any{
		"organizationId": "org-1", "limit": float64(3),
	}, credentials)
	if err != nil {
		t.Fatalf("ipos: %v", err)
	}
	if ipos := out.(map[string]any)["ipos"].([]any); len(ipos) != 1 {
		t.Fatalf("output = %#v", out)
	}
	want := "POST /data/searches/organizations,POST /data/searches/acquisitions," +
		"GET /data/entities/organizations/org-1/cards/acquiree_acquisitions," +
		"GET /data/entities/organizations/org-1/cards/ipos?limit=3"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCrunchbaseExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := crunchbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"crunchbase.get_organization", map[string]any{}},
		{"crunchbase.get_organization", map[string]any{"entityId": ".."}},
		{"crunchbase.get_organization_acquisitions", map[string]any{"organizationId": "org-1", "relationship": "other"}},
		{"crunchbase.search_acquisitions", map[string]any{"afterId": "a", "beforeId": "b", "query": []any{}}},
		{"crunchbase.get_organization_ipos", map[string]any{"afterId": "a", "beforeId": "b", "organizationId": "org-1"}},
		{"crunchbase.unknown", nil},
	} {
		_, err := crunchbaseExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "crunchbase.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCrunchbaseExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := crunchbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := crunchbaseExecute(executor, "crunchbase.autocomplete_entities", map[string]any{"query": "acme"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCrunchbaseExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":"invalid"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := crunchbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := crunchbaseExecute(executor, "crunchbase.autocomplete_entities", map[string]any{"query": "acme"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
