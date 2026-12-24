package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appstleSubscriptionsTestCredentials = `{"apiKey":"test-key"}`

func newAppstleSubscriptionsTestExecutor(t *testing.T, handler http.HandlerFunc) *appstleSubscriptionsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppstleSubscriptionsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAppstleSubscriptionsActions(t *testing.T) {
	t.Parallel()

	var queries []url.Values
	var paths []string
	body := `[{"customerId":1,"name":"Ada"}]`
	executor := newAppstleSubscriptionsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			t.Errorf("X-API-Key = %q", r.Header.Get("X-API-Key"))
		}
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.Query())
		_, _ = io.WriteString(w, body)
	})

	ctx := context.Background()
	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "appstle_subscriptions.list_customers_with_subscriptions",
		Credentials: appstleSubscriptionsTestCredentials,
		Input: map[string]any{
			"name":                          "Ada",
			"email":                         "ada@example.com",
			"activeMoreThanOneSubscription": true,
			"sort":                          []any{"id,desc", "name,asc"},
		},
	})
	if err != nil {
		t.Fatalf("list customers: %v", err)
	}
	if customers := out.(map[string]any)["customers"].([]any); len(customers) != 1 {
		t.Fatalf("customers = %#v", customers)
	}
	query := queries[0]
	if query.Get("name") != "Ada" || query.Get("email") != "ada@example.com" ||
		query.Get("activeMoreThanOneSubscription") != "true" ||
		query.Get("page") != "0" || query.Get("size") != "25" {
		t.Fatalf("query = %v", query)
	}
	if sortValues := query["sort"]; len(sortValues) != 2 || sortValues[0] != "id,desc" || sortValues[1] != "name,asc" {
		t.Fatalf("sort = %v", sortValues)
	}

	body = `{"customerId":7}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "appstle_subscriptions.get_customer_with_subscriptions",
		Credentials: appstleSubscriptionsTestCredentials,
		Input:       map[string]any{"customerId": float64(7), "cursor": "next"},
	})
	if err != nil {
		t.Fatalf("get customer: %v", err)
	}
	if customer := out.(map[string]any)["customer"].(map[string]any); customer["customerId"] != float64(7) {
		t.Fatalf("customer = %#v", customer)
	}
	if paths[1] != "/api/external/v2/subscription-customers/7" || queries[1].Get("cursor") != "next" {
		t.Fatalf("path = %s, query = %v", paths[1], queries[1])
	}

	body = `[11,22,"33",4.5]`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "appstle_subscriptions.get_valid_subscription_contract_ids",
		Credentials: appstleSubscriptionsTestCredentials,
		Input:       map[string]any{"customerId": float64(7)},
	})
	if err != nil {
		t.Fatalf("contract ids: %v", err)
	}
	contractIDs := out.(map[string]any)["contractIds"].([]any)
	if len(contractIDs) != 2 || contractIDs[0] != 11 || contractIDs[1] != 22 {
		t.Fatalf("contractIds = %#v", contractIDs)
	}
	if paths[2] != "/api/external/v2/subscription-customers/valid/7" {
		t.Fatalf("path = %s", paths[2])
	}

	body = `[{"contractId":11}]`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "appstle_subscriptions.list_customer_subscription_details",
		Credentials: appstleSubscriptionsTestCredentials,
		Input:       map[string]any{"customerId": float64(7)},
	})
	if err != nil {
		t.Fatalf("subscription details: %v", err)
	}
	if subscriptions := out.(map[string]any)["subscriptions"].([]any); len(subscriptions) != 1 {
		t.Fatalf("subscriptions = %#v", subscriptions)
	}
	if paths[3] != "/api/external/v2/subscription-customers-detail/valid/7" {
		t.Fatalf("path = %s", paths[3])
	}
}

func TestAppstleSubscriptionsNonArrayPayloads(t *testing.T) {
	t.Parallel()

	executor := newAppstleSubscriptionsTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"unexpected":true}`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appstle_subscriptions.list_customers_with_subscriptions",
		Credentials: appstleSubscriptionsTestCredentials,
	})
	if err != nil {
		t.Fatalf("list customers: %v", err)
	}
	if customers := out.(map[string]any)["customers"].([]any); len(customers) != 0 {
		t.Fatalf("customers = %#v", customers)
	}
}

func TestAppstleSubscriptionsInputErrors(t *testing.T) {
	t.Parallel()

	executor := newAppstleSubscriptionsTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})
	for name, customerID := range map[string]any{
		"zero":     float64(0),
		"negative": float64(-1),
		"fraction": float64(1.5),
		"string":   "7",
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "appstle_subscriptions.get_customer_with_subscriptions",
			Credentials: appstleSubscriptionsTestCredentials,
			Input:       map[string]any{"customerId": customerID},
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appstle_subscriptions.get_customer_with_subscriptions",
		Credentials: appstleSubscriptionsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAppstleSubscriptionsUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := ""
	executor := newAppstleSubscriptionsTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	run := func() error {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "appstle_subscriptions.list_customers_with_subscriptions",
			Credentials: appstleSubscriptionsTestCredentials,
		})
		return err
	}

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	providertest.AssertRuntimeCode(t, run(), "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusNotFound, `{"message":"missing"}`
	providertest.AssertRuntimeCode(t, run(), "invalid_input")

	status, body = http.StatusUnprocessableEntity, `{"detail":"bad filter"}`
	providertest.AssertRuntimeCode(t, run(), "invalid_input")

	status, body = http.StatusInternalServerError, `{"error":"boom"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")
}

func TestAppstleSubscriptionsCredentialAndActionErrors(t *testing.T) {
	t.Parallel()

	executor := newAppstleSubscriptionsTestExecutor(t, func(http.ResponseWriter, *http.Request) {})
	for name, credentials := range map[string]string{
		"missing":   "",
		"bad json":  "not-json",
		"blank key": `{"apiKey":"  "}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "appstle_subscriptions.list_customers_with_subscriptions",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "appstle_subscriptions.unknown",
		Credentials: appstleSubscriptionsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
