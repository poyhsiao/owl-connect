package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func loopReturnsTestExecutor(t *testing.T, handler http.HandlerFunc) *loopReturnsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLoopReturnsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLoopReturnsExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := loopReturnsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("X-Authorization") != "secret" {
			t.Errorf("x-authorization = %q", r.Header.Get("X-Authorization"))
		}
		switch r.URL.Path {
		case "/warehouse/return/list":
			_, _ = io.WriteString(w, `{"returns":[{"id":"r1","state":"open","order_id":123}],"nextPageUrl":"next"}`)
		case "/warehouse/return/details":
			_, _ = io.WriteString(w, `{"id":"r1","state":"open","customer_email":"a@b.co","line_items":[]}`)
		case "/destinations":
			_, _ = io.WriteString(w, `{"destinations":[{"id":5,"name":"Warehouse","enabled":true}]}`)
		case "/destinations/5":
			_, _ = io.WriteString(w, `{"id":5,"name":"Warehouse","enabled":true,"address":{"city":"Columbus"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"loop_returns.list_returns", map[string]any{"state": "open", "pageSize": 20}},
		{"loop_returns.get_return_details", map[string]any{"returnId": 12}},
		{"loop_returns.list_destinations", nil},
		{"loop_returns.get_destination", map[string]any{"destinationId": 5}},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	want := "GET /warehouse/return/list?pageSize=20&paginate=true&state=open,GET /warehouse/return/details?return_id=12,GET /destinations,GET /destinations/5"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v", calls)
	}
}

func TestLoopReturnsExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := loopReturnsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "loop_returns.list_destinations", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"loop_returns.get_return_details", map[string]any{"returnId": 1, "orderId": 2}, "invalid_input"},
		{"loop_returns.get_return_details", nil, "invalid_input"},
		{"loop_returns.list_returns", map[string]any{"state": "unknown"}, "invalid_input"},
		{"loop_returns.get_destination", map[string]any{"destinationId": "x"}, "invalid_input"},
		{"loop_returns.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = loopReturnsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down secret"}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "loop_returns.list_destinations", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
