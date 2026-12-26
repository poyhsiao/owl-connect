package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func TestHighergovActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "highergov-secret"
	seen := map[string]url.Values{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen[r.URL.Path] = r.URL.Query()
		_, _ = w.Write([]byte(`{
			"results":[{"id":1}],
			"meta":{"pagination":{"page":1,"pages":1,"count":1}},
			"links":{"first":"https://www.highergov.com/api-external/agency/?api_key=` + secret + `&page_number=1","last":null,"next":null,"prev":null}
		}`))
	})
	executor := NewHighergovExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "highergov.list_agencies", Credentials: creds,
		Input: map[string]any{"page_number": 1, "page_size": 10},
	})
	if err != nil {
		t.Fatalf("list_agencies: %v", err)
	}
	if seen["/agency/"].Get("api_key") != secret || seen["/agency/"].Get("page_size") != "10" {
		t.Fatalf("query = %v", seen["/agency/"])
	}
	links := out.(map[string]any)["links"].(map[string]any)
	if strings.Contains(providers.ProviderStringOrEmpty(links["first"]), secret) {
		t.Fatalf("api_key leaked in pagination link: %v", links)
	}

	cases := []struct{ action, path string }{
		{"highergov.list_opportunities", "/opportunity/"},
		{"highergov.list_contracts", "/contract/"},
		{"highergov.list_naics_codes", "/naics/"},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: creds}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := seen[tc.path]; !ok {
			t.Errorf("%s did not reach %s", tc.action, tc.path)
		}
	}

	for _, input := range []map[string]any{
		{"page_number": 0}, {"page_size": 0}, {"page_size": 101},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "highergov.list_agencies", Credentials: creds, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "highergov.list_agencies"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "highergov.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHighergovErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hg-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"Invalid key ` + secret + `"}`))
	})
	executor := NewHighergovExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "highergov.list_agencies", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
