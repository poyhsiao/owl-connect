package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const junglescoutTestCredentials = `{"apiKey":"secret","keyName":"mykey"}`

func newJunglescoutTestExecutor(t *testing.T, handler http.HandlerFunc) *JunglescoutExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JunglescoutExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJunglescoutActions(t *testing.T) {
	t.Parallel()

	executor := newJunglescoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "mykey:secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("x-api-type"); got != "junglescout" {
			t.Errorf("x-api-type = %q", got)
		}
		switch r.URL.Path {
		case "/keywords/keywords_by_asin_query":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			attributes, _ := body["data"].(map[string]any)["attributes"].(map[string]any)
			asins, _ := attributes["asins"].([]any)
			if len(asins) != 1 || asins[0] != "B0ABCDEF12" {
				t.Errorf("attributes = %#v", attributes)
			}
			_, _ = w.Write([]byte(`{"data":[{"keyword":"hat"}]}`))
		case "/keywords/historical_search_volume":
			if r.URL.Query().Get("keyword") != "hat" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[]}`))
		case "/product_database_query":
			_, _ = w.Write([]byte(`{"data":[]}`))
		case "/sales_estimates_query", "/share_of_voice":
			_, _ = w.Write([]byte(`{"data":[]}`))
		case "/keywords/keywords_by_keyword_query":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "junglescout.get_keywords_by_asin", Credentials: junglescoutTestCredentials,
		Input: map[string]any{"asins": []any{"b0abcdef12"}, "marketplace": "US"},
	})
	if err != nil || out.(map[string]any)["data"] == nil {
		t.Fatalf("get_keywords_by_asin = %#v, %v", out, err)
	}
	for _, action := range []string{
		"junglescout.get_historical_search_volume", "junglescout.search_products",
		"junglescout.get_sales_estimates", "junglescout.get_share_of_voice", "junglescout.get_keywords_by_keyword",
	} {
		input := map[string]any{
			"keyword": "hat", "start_date": "2026-01-01", "end_date": "2026-01-10",
			"asin": "B0ABCDEF12", "marketplace": "US", "search_terms": "hat",
		}
		if action == "junglescout.get_sales_estimates" {
			input["start_date"] = "2019-01-01"
			input["end_date"] = "2020-01-10"
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: junglescoutTestCredentials, Input: input,
		})
		if err != nil || out.(map[string]any)["data"] == nil {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
}

func TestJunglescoutValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJunglescoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"key secret rejected"}]}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "junglescout.get_keywords_by_asin", Credentials: junglescoutTestCredentials},
		{ActionID: "junglescout.get_share_of_voice", Credentials: junglescoutTestCredentials},
		{ActionID: "junglescout.get_historical_search_volume", Credentials: junglescoutTestCredentials, Input: map[string]any{"keyword": "hat", "start_date": "bad", "end_date": "2026-01-01"}},
		{ActionID: "junglescout.get_keywords_by_asin", Credentials: junglescoutTestCredentials, Input: map[string]any{"asins": []any{"BAD"}}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":"secret"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "junglescout.get_share_of_voice", Credentials: credentials, Input: map[string]any{"keyword": "hat"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "junglescout.get_share_of_voice", Credentials: junglescoutTestCredentials,
		Input: map[string]any{"keyword": "hat"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "junglescout.unknown", Credentials: junglescoutTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
