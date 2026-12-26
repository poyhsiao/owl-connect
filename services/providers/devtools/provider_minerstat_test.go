package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const minerstatTestCredentials = `{"apiKey":"ms-api-secret"}`

func TestMinerstatExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := `[]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMinerstatExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v2"
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `[{"coin":"BTC"}]`
	out, err := execute("minerstat.list_coins", minerstatTestCredentials, map[string]any{"list": "BTC", "algo": "SHA256"})
	if err != nil {
		t.Fatalf("list_coins: %v", err)
	}
	if lastRequest.URL.Path != "/v2/coins" || lastRequest.URL.Query().Get("list") != "BTC" || lastRequest.Header.Get("X-API-Key") != "ms-api-secret" {
		t.Fatalf("list_coins = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	if len(out.(map[string]any)["coins"].([]any)) != 1 {
		t.Fatalf("list_coins = %#v", out)
	}

	status, body = http.StatusOK, `[{"type":"GPU"}]`
	out, err = execute("minerstat.list_hardware", minerstatTestCredentials, map[string]any{"type": "GPU", "brand": "NVIDIA"})
	if err != nil {
		t.Fatalf("list_hardware: %v", err)
	}
	if lastRequest.URL.Path != "/v2/hardware" || lastRequest.URL.Query().Get("brand") != "NVIDIA" {
		t.Fatalf("list_hardware = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	if len(out.(map[string]any)["hardware"].([]any)) != 1 {
		t.Fatalf("list_hardware = %#v", out)
	}

	status, body = http.StatusOK, `[{"coin":"BTC"}]`
	out, err = execute("minerstat.list_pools", minerstatTestCredentials, map[string]any{"coin": "BTC", "type": "pool"})
	if err != nil {
		t.Fatalf("list_pools: %v", err)
	}
	if lastRequest.URL.Path != "/v2/pools" || lastRequest.URL.Query().Get("coin") != "BTC" {
		t.Fatalf("list_pools = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	if len(out.(map[string]any)["pools"].([]any)) != 1 {
		t.Fatalf("list_pools = %#v", out)
	}

	status, body = http.StatusUnauthorized, `{"message":"bad key ms-api-secret"}`
	_, err = execute("minerstat.list_coins", minerstatTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "ms-api-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusPaymentRequired, `{"message":"quota"}`
	_, err = execute("minerstat.list_coins", minerstatTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("minerstat.list_coins", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
