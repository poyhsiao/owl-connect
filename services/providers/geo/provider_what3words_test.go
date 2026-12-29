package geo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const what3wordsTestCredentials = `{"apiKey":"w3w-secret"}`

func newWhat3wordsTestExecutor(t *testing.T, handler http.HandlerFunc) *what3wordsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWhat3wordsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWhat3wordsActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery string
	executor := newWhat3wordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`{"path":"` + gotPath + `"}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "what3words.convert_to_coordinates", Input: map[string]any{"words": "filled.count.soap"},
		Credentials: what3wordsTestCredentials,
	})
	if err != nil || gotPath != "/convert-to-coordinates" || !strings.Contains(gotQuery, "words=filled.count.soap") || !strings.Contains(gotQuery, "key=w3w-secret") {
		t.Fatalf("convert_to_coordinates: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "what3words.convert_to_3wa", Input: map[string]any{"lat": 51.5, "lng": -0.1},
		Credentials: what3wordsTestCredentials,
	})
	if err != nil || gotPath != "/convert-to-3wa" || !strings.Contains(gotQuery, "coordinates=51.5%2C-0.1") {
		t.Fatalf("convert_to_3wa: err=%v query=%s", err, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "what3words.autosuggest",
		Input:       map[string]any{"input": "filled.count", "focusLat": 51.5, "focusLng": -0.1, "nResults": 3},
		Credentials: what3wordsTestCredentials,
	})
	if err != nil || gotPath != "/autosuggest" || !strings.Contains(gotQuery, "focus=51.5%2C-0.1") || !strings.Contains(gotQuery, "nResults=3") {
		t.Fatalf("autosuggest: err=%v query=%s", err, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "what3words.grid_section",
		Input:       map[string]any{"southwestLat": 51.0, "southwestLng": -0.5, "northeastLat": 52.0, "northeastLng": 0.5},
		Credentials: what3wordsTestCredentials,
	})
	if err != nil || gotPath != "/grid-section" || !strings.Contains(gotQuery, "bounding-box=51%2C-0.5%2C52%2C0.5") {
		t.Fatalf("grid_section: err=%v query=%s", err, gotQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "what3words.available_languages", Credentials: what3wordsTestCredentials,
	})
	if err != nil || gotPath != "/available-languages" {
		t.Fatalf("available_languages: err=%v path=%s", err, gotPath)
	}
}

func TestWhat3wordsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWhat3wordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"bad w3w-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "what3words.autosuggest", Input: map[string]any{"input": "filled", "focusLat": 51.5},
		Credentials: what3wordsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "what3words.convert_to_coordinates", Input: map[string]any{}, Credentials: what3wordsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "what3words.available_languages", Credentials: what3wordsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "w3w-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "what3words.available_languages", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "what3words.unknown", Credentials: what3wordsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
