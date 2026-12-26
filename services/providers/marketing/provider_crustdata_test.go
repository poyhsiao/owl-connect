package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func crustdataTestExecutor(t *testing.T, handler http.HandlerFunc) *crustdataExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCrustdataExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func crustdataExecute(executor *crustdataExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCrustdataExecutorIdentifyAndEnrich(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization, version, body string
	executor := crustdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		requests = append(requests, r.Method+" "+r.URL.Path)
		authorization, version = r.Header.Get("Authorization"), r.Header.Get("X-API-Version")
		_, _ = io.WriteString(w, `[{"matched_on":"openai.com","match_type":"domain","matches":[{"confidence_score":99,"company_data":{"name":"OpenAI"}}]}]`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := crustdataExecute(executor, "crustdata.identify_companies", map[string]any{
		"domains": []any{"openai.com"}, "exactMatch": true,
	}, credentials)
	if err != nil {
		t.Fatalf("identify: %v", err)
	}
	if body != `{"domains":["openai.com"],"exact_match":true}` {
		t.Fatalf("body = %s", body)
	}
	results := out.(map[string]any)["results"].([]any)
	if len(results) != 1 || results[0].(map[string]any)["matchedOn"] != "openai.com" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := crustdataExecute(executor, "crustdata.enrich_companies", map[string]any{
		"professionalNetworkProfileUrls": []any{"https://linkedin.com/company/openai"},
	}, credentials); err != nil {
		t.Fatalf("enrich: %v", err)
	}
	if body != `{"professional_network_profile_urls":["https://linkedin.com/company/openai"]}` {
		t.Fatalf("body = %s", body)
	}
	if authorization != "Bearer secret" || version != "2025-11-01" {
		t.Fatalf("auth=%q version=%q", authorization, version)
	}
	if strings.Join(requests, ",") != "POST /company/identify,POST /company/enrich" {
		t.Fatalf("requests = %v", requests)
	}
}

func TestCrustdataExecutorSearchAndAutocomplete(t *testing.T) {
	t.Parallel()
	var requests []string
	var body string
	executor := crustdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/company/search":
			_, _ = io.WriteString(w, `{"companies":[{"name":"Acme"}],"next_cursor":"c2","total_count":1}`)
		default:
			_, _ = io.WriteString(w, `{"suggestions":[{"value":"Acme"}]}`)
		}
	})
	credentials := `{"apiKey":"secret"}`

	out, err := crustdataExecute(executor, "crustdata.search_companies", map[string]any{
		"filters": map[string]any{"location": "US"}, "fields": []any{"name"}, "limit": float64(10),
	}, credentials)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if body != `{"fields":["name"],"filters":{"location":"US"},"limit":10}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["nextCursor"] != "c2" || out.(map[string]any)["totalCount"] != float64(1) {
		t.Fatalf("output = %#v", out)
	}
	out, err = crustdataExecute(executor, "crustdata.autocomplete_companies", map[string]any{
		"field": "name", "query": "",
	}, credentials)
	if err != nil {
		t.Fatalf("autocomplete: %v", err)
	}
	if out.(map[string]any)["suggestions"].([]any)[0].(map[string]any)["value"] != "Acme" {
		t.Fatalf("output = %#v", out)
	}
	if strings.Join(requests, ",") != "POST /company/search,POST /company/search/autocomplete" {
		t.Fatalf("requests = %v", requests)
	}
}

func TestCrustdataExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := crustdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"crustdata.identify_companies", map[string]any{}},
		{"crustdata.identify_companies", map[string]any{"domains": []any{"a.com"}, "names": []any{"A"}}},
		{"crustdata.autocomplete_companies", map[string]any{"field": "name"}},
		{"crustdata.autocomplete_companies", map[string]any{"query": "a"}},
		{"crustdata.unknown", nil},
	} {
		_, err := crustdataExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "crustdata.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCrustdataExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := crustdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := crustdataExecute(executor, "crustdata.identify_companies", map[string]any{"domains": []any{"a.com"}}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCrustdataExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"reason":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":"invalid"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := crustdataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := crustdataExecute(executor, "crustdata.identify_companies", map[string]any{"domains": []any{"a.com"}}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
