package finance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

// newTestDefillamaExecutor points a fresh executor at a test server. Free
// routes still pick their host from metadata, so every free host resolves to
// the same server in tests.
func newTestDefillamaExecutor(server *httptest.Server) *defillamaExecutor {
	executor := NewDefillamaExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	executor.freeBaseURLs = map[string]string{
		"https://api.llama.fi":         server.URL,
		"https://coins.llama.fi":       server.URL,
		"https://stablecoins.llama.fi": server.URL,
		"https://yields.llama.fi":      server.URL,
	}

	return executor
}

func TestDefillamaExecutorUsesKeyedPathAndRedactsKey(t *testing.T) {
	t.Parallel()
	var requestURI string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requestURI = r.RequestURI
		_, _ = io.WriteString(w, `{"echo":"secret-key"}`)
	})

	executor := newTestDefillamaExecutor(server)
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "defillama.get_token_protocols_by_symbol",
		Input:       map[string]any{"symbol": "uniswap"},
		Credentials: `{"apiKey":"secret-key"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if requestURI != "/secret-key/api/tokenProtocols/uniswap" {
		t.Fatalf("request URI = %q", requestURI)
	}
	data, ok := out.(map[string]any)["data"].(map[string]any)
	if !ok || data["echo"] != "[REDACTED]" {
		t.Fatalf("wrapped data = %#v, want the key redacted", out)
	}
}

func TestDefillamaExecutorUsesFreeRouteWithoutCredential(t *testing.T) {
	t.Parallel()
	var requestURI string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requestURI = r.RequestURI
		_, _ = io.WriteString(w, `{"protocols":[]}`)
	})

	executor := newTestDefillamaExecutor(server)
	out, err := executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "defillama.get_protocols"},
	)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if requestURI != "/protocols" {
		t.Fatalf("request URI = %q, want the free host path", requestURI)
	}
	if _, ok := out.(map[string]any)["data"]; !ok {
		t.Fatalf("output = %#v, want wrap", out)
	}

	// A keyed-only route cannot run without a key and never reaches the network.
	requestURI = ""
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "defillama.get_token_protocols_by_symbol",
		Input:    map[string]any{"symbol": "uniswap"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if requestURI != "" {
		t.Fatalf("keyed-only route made a request without a key: %q", requestURI)
	}
}

func TestDefillamaExecutorEscapesSegmentsAndAppendsQuery(t *testing.T) {
	t.Parallel()
	var requestURI string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requestURI = r.RequestURI
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	executor := newTestDefillamaExecutor(server)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "defillama.get_v2_chart_tvl_protocol_by_protocol_token_breakdown",
		Input: map[string]any{
			"protocol": "a/b c",
			"key":      []any{"one", "two"},
			"currency": map[string]any{"symbol": "USD"},
		},
		Credentials: `{"apiKey":"k/ey"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	want := "/k%2Fey/api/v2/chart/tvl/protocol/a%2Fb%20c/token-breakdown?currency=%7B%22symbol%22%3A%22USD%22%7D&key=one&key=two"
	if requestURI != want {
		t.Fatalf("request URI = %q, want %q", requestURI, want)
	}

	for _, value := range []string{".", ".."} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "defillama.get_tvl_by_protocol",
			Input:    map[string]any{"protocol": value},
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "defillama.get_tvl_by_protocol"},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestDefillamaExecutorCredentialParsing(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	executor := newTestDefillamaExecutor(server)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "defillama.get_token_protocols_by_symbol",
		Input:       map[string]any{"symbol": "uniswap"},
		Credentials: "not-json",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "defillama.get_token_protocols_by_symbol",
		Input:       map[string]any{"symbol": "uniswap"},
		Credentials: `{"apiKey":""}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestDefillamaExecutorUsageRoute(t *testing.T) {
	t.Parallel()
	var requestURI string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requestURI = r.RequestURI
		_, _ = io.WriteString(w, `{"creditsLeft":10}`)
	})

	executor := newTestDefillamaExecutor(server)
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "defillama.get_usage",
		Credentials: `{"apiKey":"abc"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if requestURI != "/usage/abc" {
		t.Fatalf("request URI = %q, want /usage/<key>", requestURI)
	}
	if out.(map[string]any)["creditsLeft"] != float64(10) {
		t.Fatalf("output = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "defillama.get_usage"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestDefillamaExecutorMapsErrors(t *testing.T) {
	t.Parallel()
	var status int
	var body string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	const key = "secret-key"
	executor := newTestDefillamaExecutor(server)
	credentials := `{"apiKey":"secret-key"}`
	request := contract.ExecuteRequest{
		ActionID:    "defillama.get_token_protocols_by_symbol",
		Input:       map[string]any{"symbol": "uniswap"},
		Credentials: credentials,
	}

	status, body = http.StatusTooManyRequests, `{"code":"RATE","message":"slow down secret-key"}`
	_, err := executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusTooManyRequests {
		t.Fatalf("429 error = %v", err)
	}
	if strings.Contains(runtimeError.Message, key) ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("429 message was not redacted: %q", runtimeError.Message)
	}
	if !strings.Contains(runtimeError.Message, "RATE") {
		t.Fatalf("429 message lost the upstream code: %q", runtimeError.Message)
	}

	status, body = http.StatusInternalServerError, `{"error":{"code":"BOOM","message":"kaput"}}`
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadGateway ||
		!strings.Contains(runtimeError.Message, "BOOM") ||
		!strings.Contains(runtimeError.Message, "kaput") {
		t.Fatalf("500 error = %v", err)
	}

	status, body = http.StatusNotFound, `{"message":"missing"}`
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusNotFound ||
		!strings.Contains(runtimeError.Message, "missing") {
		t.Fatalf("404 error = %v", err)
	}

	status, body = http.StatusOK, "not json"
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "defillama.not_an_action"},
	)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "other.get_token_protocols_by_symbol"},
	)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestDefillamaExecutorRedactsTransportErrors(t *testing.T) {
	t.Parallel()
	closed := providertest.NewProviderTestServer(t, func(http.ResponseWriter, *http.Request) {})
	closedURL := closed.URL
	closed.Close()

	const key = "secret-key"
	executor := NewDefillamaExecutor()
	executor.baseURL = closedURL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "defillama.get_token_protocols_by_symbol",
		Input:       map[string]any{"symbol": "uniswap"},
		Credentials: `{"apiKey":"secret-key"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), key) {
		t.Fatalf("transport error leaked the key: %v", err)
	}
}

func TestDefillamaRouteTableMatchesCatalog(t *testing.T) {
	t.Parallel()
	actions := defillamaCatalogActions(t)
	routes := defillamaRoutes()
	if len(routes) != len(actions) {
		t.Fatalf("routes = %d, catalog actions = %d", len(routes), len(actions))
	}
	for _, action := range actions {
		if _, ok := routes[action.Name]; !ok {
			t.Fatalf("action %s has no route", action.Name)
		}
	}
}

// defillamaCatalogActions reads the generated metadata next to
// services/catalog without importing the services package, which would cycle
// back here.
func defillamaCatalogActions(t *testing.T) []struct {
	ID   string `json:"id"`
	Name string `json:"name"`
} {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("..", "..", "catalog", "defillama.json"))
	if err != nil {
		t.Fatalf("read defillama metadata: %v", err)
	}
	var metadata struct {
		Actions []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatalf("parse defillama metadata: %v", err)
	}

	return metadata.Actions
}
