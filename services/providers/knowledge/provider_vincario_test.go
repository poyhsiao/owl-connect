package knowledge

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vincarioTestCredential = `{"apiKey":"vincario-key","secretKey":"vincario-secret"}`

func newVincarioTestExecutor(t *testing.T, handler http.HandlerFunc) *vincarioExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &vincarioExecutor{client: server.Client(), baseURL: server.URL}
}

func TestVincarioActions(t *testing.T) {
	t.Parallel()

	executor := newVincarioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) < 3 || parts[0] != "vincario-key" {
			t.Errorf("path = %s", r.URL.Path)
		}
		rest := strings.Join(parts[2:], "/")
		signed := "balance|vincario-key|vincario-secret"
		switch {
		case strings.HasPrefix(rest, "decode/info/"):
			signed = "VF1|info|vincario-key|vincario-secret"
			_, _ = w.Write([]byte(`{"vin":"VF1","make":"Renault"}`))
		case strings.HasPrefix(rest, "vehicle-market-value/"):
			signed = "VF1|vehicle-market-value|vincario-key|vincario-secret"
			if r.URL.Query().Get("odometer") != "50000" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"market_value":12000}`))
		default:
			_, _ = w.Write([]byte(`{"credits":42}`))
		}
		sum := sha1.Sum([]byte(signed))
		if parts[1] != hex.EncodeToString(sum[:])[:10] {
			t.Errorf("checksum = %s, want %s", parts[1], hex.EncodeToString(sum[:])[:10])
		}
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vincario.get_balance", Credentials: vincarioTestCredential,
	})
	if err != nil || out.(map[string]any)["credits"] != float64(42) {
		t.Fatalf("balance = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vincario.get_vin_decode_info", Credentials: vincarioTestCredential,
		Input: map[string]any{"vin": " vf1 "},
	})
	if err != nil || out.(map[string]any)["make"] != "Renault" {
		t.Fatalf("info = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vincario.get_vehicle_market_value", Credentials: vincarioTestCredential,
		Input: map[string]any{"vin": "VF1", "odometer": 50000, "odometerUnit": "km"},
	})
	if err != nil || out.(map[string]any)["market_value"] != float64(12000) {
		t.Fatalf("value = %#v, %v", out, err)
	}
}

func TestVincarioErrors(t *testing.T) {
	t.Parallel()

	executor := newVincarioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":true,"message":"unknown api key vincario-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vincario.decode_vin", Credentials: vincarioTestCredential,
		Input: map[string]any{"vin": "VF1"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "vincario-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vincario.decode_vin", Credentials: `{"apiKey":"k"}`,
		Input: map[string]any{"vin": "VF1"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "vincario.decode_vin", Credentials: vincarioTestCredential,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", 422)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vincario.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
