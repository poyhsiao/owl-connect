package knowledge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func currentsAPITestExecutor(t *testing.T, handler http.HandlerFunc) *currentsAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCurrentsAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func currentsAPIExecute(executor *currentsAPIExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCurrentsAPIExecutorNewsAndMetadata(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization string
	executor := currentsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"status":"ok","news":[{"id":"n1"}]}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := currentsAPIExecute(executor, "currents_api.get_latest_news", map[string]any{
		"language": "en", "page_size": float64(10),
	}, credentials)
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if out.(map[string]any)["status"] != "ok" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := currentsAPIExecute(executor, "currents_api.search_news", map[string]any{
		"keywords": "AI", "cursor": "c1",
	}, credentials); err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, action := range []string{
		"currents_api.list_available_languages",
		"currents_api.list_available_regions",
		"currents_api.list_available_categories",
	} {
		if _, err := currentsAPIExecute(executor, action, nil, credentials); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	want := "GET /v2/latest-news?language=en&page_size=10," +
		"GET /v2/search?cursor=c1&keywords=AI," +
		"GET /v2/available/languages?," +
		"GET /v2/available/regions?," +
		"GET /v2/available/categories?"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCurrentsAPIExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := currentsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"currents_api.search_news", map[string]any{"cursor": "c1", "page_number": float64(1)}},
		{"currents_api.get_latest_news", map[string]any{"page_size": "10"}},
		{"currents_api.unknown", nil},
	} {
		_, err := currentsAPIExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "currents_api.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCurrentsAPIExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := currentsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := currentsAPIExecute(executor, "currents_api.get_latest_news", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCurrentsAPIExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"errors":["invalid secret"]}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := currentsAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := currentsAPIExecute(executor, "currents_api.get_latest_news", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
