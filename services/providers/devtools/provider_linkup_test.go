package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const linkupTestCredentials = `{"apiKey":"linkup-secret"}`

func newLinkupTestExecutor(t *testing.T, handler http.HandlerFunc) *linkupExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLinkupExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLinkupActions(t *testing.T) {
	t.Parallel()

	executor := newLinkupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer linkup-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/v1/credits/balance":
			_, _ = io.WriteString(w, `{"balance":12}`)
		case "/v1/search":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body["outputType"] {
			case "searchResults":
				_, _ = io.WriteString(w, `{"results":[{"name":"Ada","url":"https://example.com"}]}`)
			case "sourcedAnswer":
				_, _ = io.WriteString(w, `{"answer":"yes","sources":[]}`)
			case "structured":
				_, _ = io.WriteString(w, `{"data":{"ok":true},"sources":[]}`)
			default:
				t.Errorf("body=%#v", body)
			}
		case "/v1/fetch":
			_, _ = io.WriteString(w, `{"markdown":"# Page"}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"linkup.get_credits_balance", "linkup.search_results", "linkup.search_answer",
		"linkup.search_structured_data", "linkup.fetch_webpage",
	} {
		input := map[string]any{}
		switch action {
		case "linkup.search_results", "linkup.search_answer":
			input["q"] = "Who is Ada?"
			input["depth"] = "standard"
		case "linkup.search_structured_data":
			input["q"] = "Who is Ada?"
			input["depth"] = "standard"
			input["structuredOutputSchema"] = `{"type":"object","properties":{"ok":{"type":"boolean"}}}`
		case "linkup.fetch_webpage":
			input["url"] = "https://example.com"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: linkupTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLinkupInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLinkupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"linkup-secret leaked"}`)
	})

	for _, input := range []map[string]any{
		{"q": "x", "depth": "standard", "fromDate": "2026-02-01", "toDate": "2026-01-01"},
		{"q": "x", "depth": "standard", "structuredOutputSchema": "not json"},
		{"depth": "standard"},
		{},
	} {
		action := "linkup.search_results"
		if _, has := input["structuredOutputSchema"]; has {
			action = "linkup.search_structured_data"
		}
		if _, has := input["q"]; !has {
			action = "linkup.fetch_webpage"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: linkupTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "linkup.get_credits_balance", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "linkup.get_credits_balance", Credentials: linkupTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "linkup-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
