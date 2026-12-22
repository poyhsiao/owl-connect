package finance

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const blocknativeTestCredentials = `{"apiKey":"secret"}`

func newBlocknativeTestExecutor(t *testing.T, handler http.HandlerFunc) *BlocknativeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &BlocknativeExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestBlocknativeChainsAndOracles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		path    string
		payload string
		field   string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "chains",
			action:  "blocknative.list_supported_chains",
			path:    "/chains",
			field:   "chains",
			payload: `[{"arch":"evm","chainId":1,"label":"Ethereum","features":["eip1559"],"icon":"i","system":"ethereum","network":"main"}]`,
			check: func(t *testing.T, first map[string]any) {
				if first["chainId"] != 1 || first["label"] != "Ethereum" || first["icon"] != "i" {
					t.Errorf("chain = %#v", first)
				}
			},
		},
		{
			name:    "oracles",
			action:  "blocknative.list_gas_oracles",
			path:    "/oracles",
			field:   "oracles",
			payload: `[{"arch":"evm","chainId":1,"label":"Ethereum","name":"eth","network":"main","addressByVersion":{"v1":"0x1"},"rpcUrl":"https://rpc","blockExplorerUrl":"https://explorer","testnet":false}]`,
			check: func(t *testing.T, first map[string]any) {
				if first["name"] != "eth" || first["testnet"] != false {
					t.Errorf("oracle = %#v", first)
				}
				if addresses := first["addressByVersion"].(map[string]any); addresses["v1"] != "0x1" {
					t.Errorf("addressByVersion = %#v", addresses)
				}
				if _, ok := first["system"]; ok {
					t.Errorf("system = %#v, want it omitted", first["system"])
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newBlocknativeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = w.Write([]byte(test.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: blocknativeTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			record := out.(map[string]any)
			items := record[test.field].([]any)
			if len(items) != 1 {
				t.Fatalf("%s = %#v", test.field, items)
			}
			test.check(t, items[0].(map[string]any))
		})
	}
}

func TestBlocknativeGasPrices(t *testing.T) {
	t.Parallel()

	var query map[string][]string
	executor := newBlocknativeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gasprices/blockprices" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = w.Write([]byte(`{"system":"ethereum","network":"main","unit":"gwei","maxPrice":10.5,"currentBlockNumber":100,"msSinceLastBlock":500,"blockPrices":[{"blockNumber":101,"estimatedTransactionCount":3,"baseFeePerGas":1.2,"blobBaseFeePerGas":0.1,"estimatedPrices":[{"confidence":99,"price":2.5,"maxPriorityFeePerGas":1.0,"maxFeePerGas":3.5}]}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "blocknative.get_gas_prices",
		Credentials: blocknativeTestCredentials,
		Input:       map[string]any{"system": "ethereum", "network": "main", "confidenceLevels": []any{90, 99}},
	})
	if err != nil {
		t.Fatalf("get_gas_prices: %v", err)
	}
	if len(query["confidenceLevels"]) != 2 || query["confidenceLevels"][0] != "90" {
		t.Errorf("confidenceLevels = %#v", query["confidenceLevels"])
	}
	record := out.(map[string]any)
	if record["maxPrice"] != 10.5 || record["currentBlockNumber"] != 100 {
		t.Errorf("output = %#v", record)
	}
	block := record["blockPrices"].([]any)[0].(map[string]any)
	if block["blobBaseFeePerGas"] != 0.1 || block["blockNumber"] != 101 {
		t.Errorf("block = %#v", block)
	}
	price := block["estimatedPrices"].([]any)[0].(map[string]any)
	if price["confidence"] != 99 || price["maxFeePerGas"] != 3.5 {
		t.Errorf("price = %#v", price)
	}
}

func TestBlocknativeDistribution(t *testing.T) {
	t.Parallel()

	var query map[string][]string
	executor := newBlocknativeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gasprices/distribution" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = w.Write([]byte(`{"system":"ethereum","network":"main","unit":"gwei","maxPrice":10,"currentBlockNumber":100,"msSinceLastBlock":500,"topNDistribution":{"distribution":[[1.5,3],[2,4]],"n":7}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "blocknative.get_gas_price_distribution",
		Credentials: blocknativeTestCredentials,
		Input:       map[string]any{"chainId": 1},
	})
	if err != nil {
		t.Fatalf("get_gas_price_distribution: %v", err)
	}
	if query["chainid"][0] != "1" {
		t.Errorf("chainid = %#v", query["chainid"])
	}
	topN := out.(map[string]any)["topNDistribution"].(map[string]any)
	if topN["n"] != 7 {
		t.Errorf("n = %#v", topN["n"])
	}
	pair := topN["distribution"].([]any)[0].([]any)
	if pair[0] != 1.5 || pair[1] != 3 {
		t.Errorf("pair = %#v", pair)
	}
}

func TestBlocknativeInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBlocknativeTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"blocknative.get_gas_prices", map[string]any{"system": "ethereum"}},
		{"blocknative.get_gas_prices", map[string]any{"chainId": 1, "system": "ethereum", "network": "main"}},
		{"blocknative.get_gas_price_distribution", map[string]any{"chainId": 2}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: blocknativeTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBlocknativeErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"msg":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusForbidden, `plain`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"msg":"bad"}`, "provider_error", http.StatusBadRequest},
		{http.StatusNotFound, ``, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `[{"arch":"evm"}]`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status)+test.payload, func(t *testing.T) {
			t.Parallel()

			executor := newBlocknativeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "blocknative.list_supported_chains",
				Credentials: blocknativeTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestBlocknativeCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBlocknativeTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "blocknative.list_supported_chains",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBlocknativeUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newBlocknativeTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "blocknative.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
