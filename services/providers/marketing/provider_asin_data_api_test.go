package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const asinDataAPITestCredentials = `{"apiKey":"secret"}`

func newAsinDataAPITestExecutor(t *testing.T, handler http.HandlerFunc) *asinDataAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &asinDataAPIExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAsinDataAPIListDestinations(t *testing.T) {
	t.Parallel()

	executor := newAsinDataAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/destinations" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("api_key") != "secret" {
			t.Fatalf("api_key = %q", query.Get("api_key"))
		}
		if query.Get("page") != "2" || query.Get("sort_by") != "name" || query.Get("search_term") != "prod" || query.Get("sort_direction") != "ascending" {
			t.Fatalf("query = %#v", query)
		}
		_, _ = io.WriteString(w, `{"destinations":[{"id":"d1"}],"request_info":{"success":true}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "asin_data_api.list_destinations",
		Credentials: asinDataAPITestCredentials,
		Input:       map[string]any{"page": 2, "sort_by": "name", "search_term": "prod", "sort_direction": "ascending"},
	})
	if err != nil {
		t.Fatalf("list_destinations: %v", err)
	}
	result := out.(map[string]any)
	if result["successful"] != true {
		t.Fatalf("successful = %#v", result["successful"])
	}
	data := result["data"].(map[string]any)
	if len(data["destinations"].([]any)) != 1 {
		t.Fatalf("data = %#v", data)
	}
}

func TestAsinDataAPIUpdateDestination(t *testing.T) {
	t.Parallel()

	executor := newAsinDataAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/destinations/d1" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		if body["name"] != "renamed" || body["enabled"] != true {
			t.Fatalf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"request_info":{"success":true}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "asin_data_api.update_destination",
		Credentials: asinDataAPITestCredentials,
		Input:       map[string]any{"destination_id": "d1", "name": "renamed", "enabled": true},
	})
	if err != nil {
		t.Fatalf("update_destination: %v", err)
	}
}

func TestAsinDataAPIClearCollectionRequests(t *testing.T) {
	t.Parallel()

	executor := newAsinDataAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Fatalf("method = %s", r.Method)
		}
		switch r.URL.Path {
		case "/collections/c1/r1":
			_, _ = io.WriteString(w, `{"request_info":{"success":true}}`)
		case "/collections/c1/r2":
			_, _ = io.WriteString(w, `{"request_info":{"success":false,"message":"missing"}}`)
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "asin_data_api.clear_collection_requests",
		Credentials: asinDataAPITestCredentials,
		Input:       map[string]any{"collection_id": "c1", "request_ids": []any{"r1", "r2"}},
	})
	if err != nil {
		t.Fatalf("clear_collection_requests: %v", err)
	}
	result := out.(map[string]any)
	if result["successful"] != false || result["error"] != "Failed to delete request IDs: r2" {
		t.Fatalf("result = %#v", result)
	}
	data := result["data"].(map[string]any)
	if data["deleted_count"] != 1 {
		t.Fatalf("deleted_count = %#v", data["deleted_count"])
	}
}

func TestAsinDataAPIInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAsinDataAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request %s", r.URL.Path)
	})

	cases := []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing collection id", "asin_data_api.get_collection", map[string]any{}},
		{"missing destination id", "asin_data_api.delete_destination", map[string]any{}},
		{"empty request ids", "asin_data_api.clear_collection_requests", map[string]any{"collection_id": "c1", "request_ids": []any{}}},
		{"blank request id", "asin_data_api.clear_collection_requests", map[string]any{"collection_id": "c1", "request_ids": []any{" "}}},
		{"no destination fields", "asin_data_api.update_destination", map[string]any{"destination_id": "d1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: asinDataAPITestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAsinDataAPIUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusForbidden, `{"message":"blocked"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"message":"bad page"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAsinDataAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "asin_data_api.get_collection",
				Credentials: asinDataAPITestCredentials,
				Input:       map[string]any{"collection_id": "c1"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAsinDataAPICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAsinDataAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "asin_data_api.get_collection",
			Credentials: credentials,
			Input:       map[string]any{"collection_id": "c1"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAsinDataAPIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewAsinDataAPIExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "asin_data_api.nope", Credentials: asinDataAPITestCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
