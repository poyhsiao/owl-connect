package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const handelsregisterAITestCredentials = `{"apiKey":"test-key"}`

func newHandelsregisterAITestExecutor(t *testing.T, handler http.HandlerFunc) *handelsregisterAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHandelsregisterAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHandelsregisterAISearch(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	executor := newHandelsregisterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("x-api-key"), r.URL.Query()
		if r.URL.Path != "/v1/search-organizations" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"results":[{"entity_id":"e1"}],"total":1,"meta":{"request_credit_cost":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "handelsregister_ai.search_organizations",
		Input: map[string]any{
			"q":       "Acme",
			"skip":    float64(10),
			"limit":   float64(5),
			"filters": map[string]any{"city": "Berlin"},
		},
		Credentials: handelsregisterAITestCredentials,
	})
	if err != nil {
		t.Fatalf("search_organizations: %v", err)
	}
	if gotKey != "test-key" || gotQuery.Get("q") != "Acme" || gotQuery.Get("skip") != "10" || gotQuery.Get("limit") != "5" {
		t.Fatalf("key = %q, query = %#v", gotKey, gotQuery)
	}
	if gotQuery.Get("filters") != `{"city":"Berlin"}` {
		t.Fatalf("filters = %q", gotQuery.Get("filters"))
	}
	if out.(map[string]any)["total"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}
}

func TestHandelsregisterAIFetch(t *testing.T) {
	t.Parallel()

	var gotFeatures []string
	executor := newHandelsregisterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotFeatures = r.URL.Query()["feature"]
		if r.URL.Path != "/v1/fetch-organization" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"entity_id":"e1","name":"Acme","meta":{"credits_remaining":"10"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "handelsregister_ai.fetch_organization",
		Input: map[string]any{
			"q": "Acme", "features": []any{"financial_kpi", "shareholders"}, "ai_search": "on-default",
		},
		Credentials: handelsregisterAITestCredentials,
	})
	if err != nil {
		t.Fatalf("fetch_organization: %v", err)
	}
	if len(gotFeatures) != 2 || gotFeatures[0] != "financial_kpi" || gotFeatures[1] != "shareholders" {
		t.Fatalf("features = %#v", gotFeatures)
	}
	if out.(map[string]any)["name"] != "Acme" {
		t.Fatalf("out = %#v", out)
	}
}

func TestHandelsregisterAIInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHandelsregisterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing q", map[string]any{}},
		{"realtime with related persons", map[string]any{"q": "x", "realtime_mode": "handelsregister-default", "features": []any{"related_persons"}}},
		{"realtime with publications", map[string]any{"q": "x", "realtime_mode": "handelsregister-default", "features": []any{"publications"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "handelsregister_ai.fetch_organization", Input: test.input, Credentials: handelsregisterAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHandelsregisterAIMalformedResponses(t *testing.T) {
	t.Parallel()

	executor := newHandelsregisterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `nope`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "handelsregister_ai.search_organizations", Input: map[string]any{"q": "x"}, Credentials: handelsregisterAITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestHandelsregisterAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"detail":[{"msg":"bad q"}]}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newHandelsregisterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "handelsregister_ai.search_organizations", Input: map[string]any{"q": "x"}, Credentials: handelsregisterAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestHandelsregisterAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newHandelsregisterAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "handelsregister_ai.search_organizations", Input: map[string]any{"q": "x"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestHandelsregisterAIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewHandelsregisterAIExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "handelsregister_ai.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
