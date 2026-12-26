package finance

import (
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openseaCredentials = `{"apiKey":"sea-secret"}`

func newOpenseaTestExecutor(t *testing.T, handler http.HandlerFunc) *openseaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenseaExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpenseaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{
			"opensea.search",
			map[string]any{"query": "bored", "chains": []any{"ethereum"}, "assetTypes": []any{"nft"}, "limit": 5},
			"/api/v2/search", "asset_types=nft&chains=ethereum&limit=5&query=bored",
			`{"results":[{"name":"BAYC"}]}`,
		},
		{"opensea.get_collection", map[string]any{"slug": "bayc"}, "/api/v2/collections/bayc", "", `{"collection":"bayc","name":"BAYC"}`},
		{"opensea.get_collection_stats", map[string]any{"slug": "bayc"}, "/api/v2/collections/bayc/stats", "", `{"total":{"volume":1}}`},
		{
			"opensea.list_collection_nfts",
			map[string]any{"slug": "bayc", "traits": map[string]any{"background": "red"}, "limit": 2, "next": "abc"},
			"/api/v2/collection/bayc/nfts", "limit=2&next.value=abc&traits=%7B%22background%22%3A%22red%22%7D",
			`{"nfts":[{"identifier":"1","name":"NFT 1"}],"next":"n2","previous":null}`,
		},
		{"opensea.list_collection_traits", map[string]any{"slug": "bayc"}, "/api/v2/traits/bayc", "", `{"traits":[]}`},
		{
			"opensea.list_collection_offers",
			map[string]any{"slug": "bayc", "limit": 3},
			"/api/v2/offers/collection/bayc", "limit=3",
			`{"offers":[{"order_hash":"0x1","price":{"value":"100","currency":{"symbol":"ETH"}}}],"next":null}`,
		},
		{
			"opensea.get_best_nft_listing",
			map[string]any{"slug": "bayc", "identifier": "1", "includePrivateListings": true},
			"/api/v2/listings/collection/bayc/nfts/1/best", "include_private_listings=true",
			`{"order_hash":"0x2","price":{"value":"200","currency":{"symbol":"ETH"}}}`,
		},
		{"opensea.get_best_nft_offer", map[string]any{"slug": "bayc", "identifier": "1"}, "/api/v2/offers/collection/bayc/nfts/1/best", "", `{"order_hash":"0x3"}`},
		{
			"opensea.get_nft",
			map[string]any{"chain": "ethereum", "address": "0xabc", "identifier": "1"},
			"/api/v2/chain/ethereum/contract/0xabc/nfts/1", "",
			`{"nft":{"identifier":"1","contract":{"address":"0xabc"}}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newOpenseaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("x-api-key") != "sea-secret" {
					t.Errorf("missing x-api-key")
				}
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openseaCredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("Execute: %v, out=%v", err, out)
			}
		})
	}
}

func TestOpenseaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenseaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":["sea-secret rejected"]}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"opensea.search", map[string]any{}},
		{"opensea.get_collection", map[string]any{}},
		{"opensea.get_nft", map[string]any{"chain": "ethereum", "address": "0x1"}},
		{"opensea.get_best_nft_listing", map[string]any{"slug": "bayc"}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: openseaCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "opensea.get_collection", Input: map[string]any{"slug": "bayc"}, Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opensea.get_collection", Input: map[string]any{"slug": "bayc"}, Credentials: openseaCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sea-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opensea.unknown", Credentials: openseaCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenseaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "opensea.get_collection", Input: map[string]any{"slug": "bayc"}, Credentials: openseaCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
