package productivity

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const headoutTestCredentials = `{"apiKey":"ho_live_secret"}`

func newHeadoutTestExecutor(t *testing.T, handler http.HandlerFunc) *headoutExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHeadoutExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHeadoutActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newHeadoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Headout-Auth") != "ho_live_secret" {
			t.Errorf("Headout-Auth = %q", r.Header.Get("Headout-Auth"))
		}
		_, _ = io.WriteString(w, `{"items":[{"code":"NYC"}],"total":1,"nextUrl":null}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "headout.list_cities", Credentials: headoutTestCredentials,
		Input: map[string]any{"limit": 10},
	})
	if err != nil {
		t.Fatalf("list_cities: %v", err)
	}
	record := out.(map[string]any)
	if len(record["cities"].([]any)) != 1 || record["pagination"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("list_cities = %#v", record)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "headout.list_products_by_city", Credentials: headoutTestCredentials,
		Input: map[string]any{"cityCode": "NYC"},
	})
	if err != nil {
		t.Fatalf("list_products_by_city: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "headout.get_booking", Credentials: headoutTestCredentials,
		Input: map[string]any{"bookingId": "b 1"},
	})
	if err != nil {
		t.Fatalf("get_booking: %v", err)
	}
	if len(seen) != 3 || !strings.Contains(seen[0], "limit=10") ||
		!strings.Contains(seen[1], "cityCode=NYC") || seen[2] != "GET /booking/b%201" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHeadoutValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHeadoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad ho_live_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "headout.list_categories_by_city", Credentials: headoutTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "headout.list_cities", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "headout.list_cities", Credentials: headoutTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "ho_live_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "headout.unknown", Credentials: headoutTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
