package productivity

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestBookingmoodExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var queries []map[string][]string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		queries = append(queries, r.URL.Query())
		switch r.URL.Path {
		case "/v1/products":
			_, _ = io.WriteString(w, `[{"id":"p1","name":"Room"}]`)
		case "/v1/bookings":
			_, _ = io.WriteString(w, `[{"id":"b1"}]`)
		case "/v1/availability":
			_, _ = io.WriteString(w, `[{"date":"2026-01-01","available":true}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewBookingmoodExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bookingmood.list_products",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"limit": float64(5), "organization_id": "org-1"},
	})
	if err != nil {
		t.Fatalf("list_products: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if products := out.(map[string]any)["products"].([]any); len(products) != 1 {
		t.Fatalf("products = %#v", products)
	}
	if queries[0]["select"][0] != "*" || queries[0]["limit"][0] != "5" || queries[0]["organization_id"][0] != "org-1" {
		t.Fatalf("query = %#v", queries[0])
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bookingmood.list_bookings",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"select": "id"},
	})
	if err != nil || queries[1]["select"][0] != "id" {
		t.Fatalf("list_bookings: %v query = %#v", err, queries[1])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bookingmood.query_availability",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"product_id": "p1", "start": "2026-01-01"},
	})
	if err != nil {
		t.Fatalf("query_availability: %v", err)
	}
	if availability := out.(map[string]any)["availability"].([]any); len(availability) != 1 {
		t.Fatalf("availability = %#v", availability)
	}
	if queries[2]["product_id"][0] != "p1" || queries[2]["start"][0] != "2026-01-01" {
		t.Fatalf("query = %#v", queries[2])
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bookingmood.query_availability",
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bookingmood.list_products"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bookingmood.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad key"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL+"/v1"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bookingmood.list_products", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
