package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const alchemyTestCredentials = `{"apiKey":"secret"}`

func TestAlchemyExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody map[string]any
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		lastBody = nil
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &lastBody)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewAlchemyExecutor()
	executor.client = server.Client()
	executor.rpcBaseURL = server.URL + "/v2"
	executor.nftBaseURL = server.URL + "/nft/v3"

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: alchemyTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if got := lastRequest.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("%s Authorization = %q", action, got)
		}

		return out.(map[string]any)
	}

	status, body = http.StatusOK, `{
		"jsonrpc": "2.0",
		"id": 1,
		"result": {
			"address": "0xabc",
			"pageKey": "next",
			"tokenBalances": [
				{"contractAddress": "0x1", "tokenBalance": "0x10"},
				{"contractAddress": "0x2"}
			]
		}
	}`
	result := execute("alchemy.get_token_balances", map[string]any{
		"address":   " 0xabc ",
		"tokenSpec": []any{"0x1", "0x2"},
		"pageKey":   "page",
		"maxCount":  10,
	})
	if lastRequest.URL.Path != "/v2" || lastBody["method"] != "alchemy_getTokenBalances" {
		t.Fatalf("get_token_balances request = %s %#v", lastRequest.URL.Path, lastBody)
	}
	params, _ := lastBody["params"].([]any)
	if len(params) != 3 || params[0] != "0xabc" {
		t.Fatalf("get_token_balances params = %#v", params)
	}
	options, _ := params[2].(map[string]any)
	if options["pageKey"] != "page" || options["maxCount"] != float64(10) {
		t.Fatalf("get_token_balances options = %#v", options)
	}
	if result["address"] != "0xabc" || result["pageKey"] != "next" {
		t.Fatalf("get_token_balances result = %#v", result)
	}
	balances, _ := result["tokenBalances"].([]any)
	if len(balances) != 2 {
		t.Fatalf("tokenBalances = %#v", balances)
	}
	first, _ := balances[0].(map[string]any)
	if first["contractAddress"] != "0x1" || first["tokenBalance"] != "0x10" || first["error"] != nil {
		t.Fatalf("first balance = %#v", first)
	}

	status, body = http.StatusOK, `{"result":{"name":"Token","symbol":"TKN","decimals":18,"logo":"https://example.com/logo.png"}}`
	result = execute("alchemy.get_token_metadata", map[string]any{"contractAddress": "0xtoken"})
	if params, _ := lastBody["params"].([]any); len(params) != 1 || params[0] != "0xtoken" {
		t.Fatalf("get_token_metadata params = %#v", lastBody["params"])
	}
	if result["name"] != "Token" || result["decimals"] != float64(18) || result["logo"] != "https://example.com/logo.png" {
		t.Fatalf("get_token_metadata result = %#v", result)
	}

	status, body = http.StatusOK, `{"result":"No transfers found"}`
	result = execute("alchemy.get_asset_transfers", map[string]any{
		"fromBlock":        "0x1",
		"excludeZeroValue": true,
		"category":         []any{"external", "erc20"},
	})
	params, _ = lastBody["params"].([]any)
	transfersInput, _ := params[0].(map[string]any)
	if transfersInput["fromBlock"] != "0x1" || transfersInput["excludeZeroValue"] != true {
		t.Fatalf("get_asset_transfers params = %#v", transfersInput)
	}
	if category, _ := transfersInput["category"].([]any); len(category) != 2 {
		t.Fatalf("get_asset_transfers category = %#v", transfersInput["category"])
	}
	if result["message"] != "No transfers found" || result["pageKey"] != nil {
		t.Fatalf("get_asset_transfers result = %#v", result)
	}
	if transfers, _ := result["transfers"].([]any); len(transfers) != 0 {
		t.Fatalf("get_asset_transfers transfers = %#v", result["transfers"])
	}

	status, body = http.StatusOK, `{"result":{"pageKey":"k2","transfers":[{"hash":"0xdead"}]}}`
	result = execute("alchemy.get_asset_transfers", map[string]any{"toAddress": "0xto"})
	transfers, _ := result["transfers"].([]any)
	if len(transfers) != 1 || result["pageKey"] != "k2" || result["message"] != nil {
		t.Fatalf("get_asset_transfers object result = %#v", result)
	}

	status, body = http.StatusOK, `{"ownedNfts":[{"tokenId":"1"}],"totalCount":2,"pageKey":"pk","validAt":{"blockNumber":1}}`
	result = execute("alchemy.get_nfts_for_owner", map[string]any{
		"owner":               "0xowner",
		"contractAddresses":   []any{"0x1", "0x2"},
		"withMetadata":        true,
		"pageSize":            5,
		"tokenUriTimeoutInMs": 100,
	})
	if lastRequest.URL.Path != "/nft/v3/getNFTsForOwner" {
		t.Fatalf("get_nfts_for_owner path = %s", lastRequest.URL.Path)
	}
	query := lastRequest.URL.Query()
	if query.Get("owner") != "0xowner" || query.Get("withMetadata") != "true" || query.Get("pageSize") != "5" ||
		query.Get("tokenUriTimeoutInMs") != "100" {
		t.Fatalf("get_nfts_for_owner query = %s", lastRequest.URL.RawQuery)
	}
	if addresses := query["contractAddresses[]"]; len(addresses) != 2 || addresses[0] != "0x1" {
		t.Fatalf("get_nfts_for_owner contractAddresses = %#v", addresses)
	}
	if result["totalCount"] != 2 || result["pageKey"] != "pk" {
		t.Fatalf("get_nfts_for_owner result = %#v", result)
	}
	if _, ok := result["validAt"].(map[string]any); !ok {
		t.Fatalf("get_nfts_for_owner validAt = %#v", result["validAt"])
	}

	status, body = http.StatusOK, `{"contractAddress":"0xnft","tokenId":"7"}`
	result = execute("alchemy.get_nft_metadata", map[string]any{
		"contractAddress":     "0xnft",
		"tokenId":             "7",
		"tokenType":           "ERC721",
		"tokenUriTimeoutInMs": 50,
	})
	if lastRequest.URL.Path != "/nft/v3/getNFTMetadata" {
		t.Fatalf("get_nft_metadata path = %s", lastRequest.URL.Path)
	}
	query = lastRequest.URL.Query()
	if query.Get("contractAddress") != "0xnft" || query.Get("tokenId") != "7" || query.Get("tokenType") != "ERC721" {
		t.Fatalf("get_nft_metadata query = %s", lastRequest.URL.RawQuery)
	}
	if nft, _ := result["nft"].(map[string]any); nft["tokenId"] != "7" {
		t.Fatalf("get_nft_metadata result = %#v", result)
	}
}

func TestAlchemyExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call: %s", r.URL.Path)
	})
	executor := NewAlchemyExecutor()
	executor.client = server.Client()
	executor.rpcBaseURL = server.URL + "/v2"
	executor.nftBaseURL = server.URL + "/nft/v3"

	execute := func(action string, input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: alchemyTestCredentials,
		})

		return err
	}

	providertest.AssertRuntimeCode(t, execute("alchemy.get_token_balances", map[string]any{}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("alchemy.get_token_balances", map[string]any{"address": "0xabc", "tokenSpec": "  "}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("alchemy.get_token_metadata", map[string]any{"contractAddress": " "}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("alchemy.get_nft_metadata", map[string]any{"contractAddress": "0xnft"}), "invalid_input")
	providertest.AssertRuntimeCode(t, execute("alchemy.nope", map[string]any{}), "action_not_found")
}

func TestAlchemyExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusInternalServerError
	body := `{"message":"upstream exploded"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := NewAlchemyExecutor()
	executor.client = server.Client()
	executor.rpcBaseURL = server.URL + "/v2"
	executor.nftBaseURL = server.URL + "/nft/v3"

	execute := func(action string, input map[string]any) error {
		t.Helper()
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: alchemyTestCredentials,
		})

		return err
	}

	providertest.RequireRuntimeStatus(t, execute("alchemy.get_token_metadata", map[string]any{"contractAddress": "0x1"}), "provider_error", http.StatusBadGateway)

	status, body = http.StatusBadRequest, `{"message":"bad address"}`
	providertest.RequireRuntimeStatus(t, execute("alchemy.get_token_metadata", map[string]any{"contractAddress": "0x1"}), "invalid_input", http.StatusUnprocessableEntity)

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	providertest.RequireRuntimeStatus(t, execute("alchemy.get_token_metadata", map[string]any{"contractAddress": "0x1"}), "rate_limited", http.StatusTooManyRequests)

	status, body = http.StatusOK, `{"jsonrpc":"2.0","id":1,"error":{"message":"invalid argument"}}`
	providertest.RequireRuntimeStatus(t, execute("alchemy.get_token_metadata", map[string]any{"contractAddress": "0x1"}), "invalid_input", http.StatusUnprocessableEntity)

	status, body = http.StatusOK, `{"result":[]}`
	providertest.AssertRuntimeCode(t, execute("alchemy.get_token_metadata", map[string]any{"contractAddress": "0x1"}), "provider_error")
}

func TestAlchemyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	executor := NewAlchemyExecutor()
	executor.client = server.Client()
	executor.rpcBaseURL = server.URL + "/v2"
	executor.nftBaseURL = server.URL + "/nft/v3"

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "alchemy.get_token_metadata",
			Input:       map[string]any{"contractAddress": "0x1"},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAlchemyProxyRestrictsEndpoints(t *testing.T) {
	t.Parallel()

	proxy := NewAlchemyProxy()
	_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/other/path", Credentials: alchemyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "proxy_not_supported", http.StatusBadGateway)

	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/v2", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
