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

const coresignalTestCredentials = `{"apiKey":"coresignal-secret"}`

func newCoresignalTestExecutor(t *testing.T, handler http.HandlerFunc) *coresignalExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoresignalExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoresignalActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newCoresignalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("apikey") != "coresignal-secret" {
			t.Errorf("apikey = %q", r.Header.Get("apikey"))
		}
		switch r.URL.Path {
		case "/company_base/search/filter":
			_, _ = io.WriteString(w, `[{"id":101},{"id":202}]`)
		case "/company_base/search/filter/preview":
			if r.URL.Query().Get("page") != "2" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":101,"name":"Acme"}]`)
		case "/company_base/collect/101":
			if len(r.URL.Query()["fields"]) != 2 {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"id":101,"name":"Acme"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "coresignal.search_base_companies",
		Input:       map[string]any{"filters": map[string]any{"website": "example.com"}},
		Credentials: coresignalTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_base_companies: %v", err)
	}
	if len(out.(map[string]any)["ids"].([]any)) != 2 {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "coresignal.preview_base_companies",
		Input:       map[string]any{"page": float64(2), "website": "example.com"},
		Credentials: coresignalTestCredentials,
	})
	if err != nil {
		t.Fatalf("preview_base_companies: %v", err)
	}
	if len(out.(map[string]any)["records"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "coresignal.collect_base_company",
		Input:       map[string]any{"companyIdentifier": "101", "fields": []any{"id", "name"}},
		Credentials: coresignalTestCredentials,
	})
	if err != nil {
		t.Fatalf("collect_base_company: %v", err)
	}
	if out.(map[string]any)["company"].(map[string]any)["name"] != "Acme" {
		t.Fatalf("out = %#v", out)
	}
	if len(seen) != 3 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestCoresignalValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCoresignalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"coresignal-secret invalid"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"coresignal.collect_base_company", map[string]any{}, coresignalTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"coresignal.search_base_companies", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coresignal.search_base_companies", Credentials: coresignalTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "coresignal-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
