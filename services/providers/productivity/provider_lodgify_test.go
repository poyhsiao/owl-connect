package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func lodgifyTestExecutor(t *testing.T, handler http.HandlerFunc) *lodgifyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLodgifyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLodgifyExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := lodgifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("X-ApiKey") != "secret" {
			t.Errorf("x-apikey = %q", r.Header.Get("X-ApiKey"))
		}
		switch {
		case r.URL.Path == "/v2/properties" && r.URL.Query().Get("includeCount") == "true":
			_, _ = io.WriteString(w, `{"count":1,"items":[{"id":7,"name":"Villa"}]}`)
		case r.URL.Path == "/v2/properties/7":
			_, _ = io.WriteString(w, `{"id":7,"name":"Villa"}`)
		case r.URL.Path == "/v2/properties/7/rooms":
			_, _ = io.WriteString(w, `[{"id":9,"name":"Bedroom"}]`)
		case r.URL.Path == "/v2/availability/7":
			_, _ = io.WriteString(w, `[{"room_type_id":9,"start":"2026-01-01","end":"2026-01-02","available":2}]`)
		case r.URL.Path == "/v2/quote/7":
			_, _ = io.WriteString(w, `{"total_including_vat":120.5,"currency_code":"EUR"}`)
		case r.URL.Path == "/v2/reservations/bookings":
			_, _ = io.WriteString(w, `{"count":1,"items":[{"id":11,"status":"Confirmed"}]}`)
		case r.URL.Path == "/v2/reservations/bookings/11":
			_, _ = io.WriteString(w, `{"id":11,"status":"Confirmed"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"lodgify.list_properties", map[string]any{"page": 1, "size": 10, "includeCount": true}},
		{"lodgify.get_property", map[string]any{"propertyId": 7}},
		{"lodgify.list_property_rooms", map[string]any{"propertyId": 7}},
		{"lodgify.get_property_availability", map[string]any{"propertyId": 7, "from": "2026-01-01", "to": "2026-01-02"}},
		{"lodgify.get_quote", map[string]any{"propertyId": 7, "from": "2026-01-01", "to": "2026-01-02", "roomTypeId": 9, "adults": 2}},
		{"lodgify.list_bookings", map[string]any{"page": 1, "size": 10, "stayFilter": "Upcoming"}},
		{"lodgify.get_booking", map[string]any{"bookingId": 11}},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	want := "GET /v2/properties?includeCount=true&page=1&size=10,GET /v2/properties/7,GET /v2/properties/7/rooms,GET /v2/availability/7?from=2026-01-01&to=2026-01-02,GET /v2/quote/7?from=2026-01-01&guest_breakdown%5Badults%5D=2&roomTypes%5B0%5D.Id=9&to=2026-01-02,GET /v2/reservations/bookings?page=1&size=10&stayFilter=Upcoming,GET /v2/reservations/bookings/11"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls =\n%v\nwant\n%s", calls, want)
	}
}

func TestLodgifyExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := lodgifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "lodgify.list_properties", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"lodgify.get_property", map[string]any{"propertyId": 0}, "invalid_input"},
		{"lodgify.get_property_availability", map[string]any{"propertyId": 7, "from": "", "to": "2026-01-02"}, "invalid_input"},
		{"lodgify.get_quote", map[string]any{"propertyId": 7, "from": "2026-01-01", "to": "2026-01-02", "roomTypeId": 9}, "invalid_input"},
		{"lodgify.list_bookings", map[string]any{"stayFilter": "Invalid"}, "invalid_input"},
		{"lodgify.list_properties", map[string]any{"includeCount": "yes"}, "invalid_input"},
		{"lodgify.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = lodgifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"rate limited for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lodgify.list_properties", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
