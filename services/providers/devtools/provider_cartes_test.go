package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cartesTestCredentials = `{"apiKey":"test-token"}`

func newCartesTestExecutor(t *testing.T, handler http.HandlerFunc) *cartesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCartesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCartesListMaps(t *testing.T) {
	t.Parallel()

	var path, query, authorization string
	executor := newCartesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query, authorization = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"uuid":"m1"}],"current_page":1}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cartes.list_maps",
		Input:       map[string]any{"ids": []any{"a", "b"}, "withMine": true, "page": float64(2)},
		Credentials: cartesTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_maps: %v", err)
	}
	if path != "/maps" || authorization != "test-token" {
		t.Fatalf("request = %q %q", path, authorization)
	}
	for _, fragment := range []string{"ids%5B%5D=a", "ids%5B%5D=b", "withMine=true", "page=2"} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("query %q missing %q", query, fragment)
		}
	}
	payload := out.(map[string]any)
	if len(payload["maps"].([]any)) != 1 || payload["page"].(map[string]any)["current_page"] != float64(1) {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestCartesCreateMarker(t *testing.T) {
	t.Parallel()

	var method, path string
	var body map[string]any
	executor := newCartesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"id":5,"description":"hello"}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cartes.create_marker",
		Input:       map[string]any{"mapUuid": "m1", "lat": float64(1.5), "lng": float64(2.5), "description": "hello", "categoryId": float64(3)},
		Credentials: cartesTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_marker: %v", err)
	}
	if method != http.MethodPost || path != "/maps/m1/markers" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["lat"] != float64(1.5) || body["category"] != float64(3) || body["description"] != "hello" {
		t.Fatalf("body = %#v", body)
	}
	if _, ok := body["map_token"]; ok {
		t.Fatalf("unexpected map_token in body: %#v", body)
	}
	if out.(map[string]any)["marker"].(map[string]any)["id"] != float64(5) {
		t.Fatalf("out = %#v", out)
	}
}

func TestCartesMarkerMapTokenQuery(t *testing.T) {
	t.Parallel()

	var path, query string
	var body map[string]any
	executor := newCartesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.Query().Get("map_token")
		body = nil
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"id":5}`))
	})
	ctx := context.Background()
	input := map[string]any{"mapUuid": "m1", "markerId": float64(5), "mapToken": "tok"}

	for _, action := range []string{"cartes.update_marker", "cartes.create_marker_location"} {
		if action == "cartes.create_marker_location" {
			input["lat"], input["lng"] = float64(1), float64(2)
		}
		_, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: cartesTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if query != "tok" {
			t.Fatalf("%s map_token query = %q", action, query)
		}
		if _, ok := body["map_token"]; ok {
			t.Fatalf("%s unexpected map_token in body: %#v", action, body)
		}
		if action == "cartes.update_marker" && path != "/maps/m1/markers/5" {
			t.Fatalf("path = %q", path)
		}
		if action == "cartes.create_marker_location" && path != "/maps/m1/markers/5/locations" {
			t.Fatalf("path = %q", path)
		}
	}
}

func TestCartesInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newCartesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"cartes.get_map", map[string]any{}},
		{"cartes.search_maps", map[string]any{}},
		{"cartes.get_marker", map[string]any{"mapUuid": "m1", "markerId": float64(0)}},
		{"cartes.create_marker", map[string]any{"mapUuid": "m1", "lng": float64(2)}},
		{"cartes.create_marker", map[string]any{"mapUuid": "m1", "lat": float64(1), "lng": float64(2)}},
		{"cartes.create_marker", map[string]any{"mapUuid": "m1", "lat": float64(1), "lng": float64(2), "categoryId": float64(1), "categoryName": "x"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: cartesTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestCartesUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newCartesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cartes.get_current_user",
		Credentials: cartesTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestCartesCredentialError(t *testing.T) {
	t.Parallel()

	executor := newCartesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cartes.get_current_user"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
