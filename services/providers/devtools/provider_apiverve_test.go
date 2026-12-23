package devtools

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apiverveTestCredentials = `{"apiKey":"test-key"}`

func newApiverveTestExecutor(t *testing.T, handler http.HandlerFunc) *apiverveExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApiverveExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestApiverveGetWordDefinition(t *testing.T) {
	t.Parallel()

	var path, apiKey string
	var query url.Values
	executor := newApiverveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, apiKey, query = r.URL.Path, r.Header.Get("X-API-Key"), r.URL.Query()
		_, _ = w.Write([]byte(`{"status":"ok","data":{"word":"owl","definitionCount":2,"definitions":["a bird","a thing"]}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiverve.get_word_definition",
		Input:       map[string]any{"word": "owl"},
		Credentials: apiverveTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_word_definition: %v", err)
	}
	if path != "/v1/dictionary" || apiKey != "test-key" || query.Get("word") != "owl" {
		t.Fatalf("request = %q %q %#v", path, apiKey, query)
	}
	payload := out.(map[string]any)
	if payload["word"] != "owl" || payload["definitionCount"] != float64(2) {
		t.Fatalf("payload = %#v", payload)
	}
	if definitions := payload["definitions"].([]string); len(definitions) != 2 {
		t.Fatalf("definitions = %#v", definitions)
	}
}

func TestApiverveConvertCurrency(t *testing.T) {
	t.Parallel()

	executor := newApiverveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("from") != "USD" || r.URL.Query().Get("to") != "EUR" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"status":"ok","data":{"from":"USD","to":"EUR","value":10,"convertedValue":9,"rate":0.9,"change24h":null,"change24hPct":0.1,"changeDirection":"up","high24h":0.95,"low24h":0.88}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiverve.convert_currency",
		Input:       map[string]any{"value": float64(10), "from": "usd", "to": "eur"},
		Credentials: apiverveTestCredentials,
	})
	if err != nil {
		t.Fatalf("convert_currency: %v", err)
	}
	payload := out.(map[string]any)
	if payload["convertedValue"] != float64(9) || payload["change24h"] != nil || payload["changeDirection"] != "up" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestApiverveEnvelopeError(t *testing.T) {
	t.Parallel()

	executor := newApiverveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"error","error":"invalid word"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiverve.get_word_definition",
		Input:       map[string]any{"word": "owl"},
		Credentials: apiverveTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestApiverveInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newApiverveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"apiverve.get_word_definition", map[string]any{}},
		{"apiverve.get_airport_distance", map[string]any{"iata1": "JFK", "iata2": "X"}},
		{"apiverve.get_air_quality", map[string]any{}},
		{"apiverve.lookup_airlines", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: apiverveTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestApiverveUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newApiverveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiverve.generate_advice",
		Credentials: apiverveTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestApiverveCredentialError(t *testing.T) {
	t.Parallel()

	executor := newApiverveTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "apiverve.generate_advice"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
