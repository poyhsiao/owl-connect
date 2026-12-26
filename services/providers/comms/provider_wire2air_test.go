package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wire2AirTestCredentials = `{"apiKey":"wire-secret"}`

func newWire2AirTestExecutor(t *testing.T, handler http.HandlerFunc) *wire2AirExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWire2AirExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWire2AirActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotAuth, gotQuery, gotBody string
	executor := newWire2AirTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("apikey"), r.URL.RawQuery
		raw := make([]byte, r.ContentLength)
		if r.ContentLength > 0 {
			_, _ = r.Body.Read(raw)
		}
		gotBody = string(raw)
		w.Header().Set("content-type", "application/json")
		switch {
		case gotPath == "/message" && gotMethod == http.MethodPost:
			_, _ = w.Write([]byte(`{"StatusMessage":"sent","MessageID":"m1"}`))
		case gotPath == "/message/inbox":
			_, _ = w.Write([]byte(`{"messages":[{"id":"i1"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "wire2air.send_message",
		Input:       map[string]any{"to": "+15551111", "from": "+15552222", "text": "hi", "replyPath": "https://example/hook"},
		Credentials: wire2AirTestCredentials,
	})
	if err != nil || gotAuth != "wire-secret" || out.(map[string]any)["MessageID"] != "m1" ||
		!strings.Contains(gotBody, `"replypath":"https://example/hook"`) {
		t.Fatalf("send_message: out=%#v err=%v body=%s", out, err, gotBody)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "wire2air.list_inbound_messages",
		Input:       map[string]any{"dateFrom": "1/1/2026", "dateTo": "1/5/2026", "page": 2, "pageSize": 10},
		Credentials: wire2AirTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "datefrom=1%2F1%2F2026") || !strings.Contains(gotQuery, "PageNo=2") ||
		!strings.Contains(gotQuery, "PageSize=10") || len(out.(map[string]any)["messages"].([]any)) != 1 {
		t.Fatalf("list_inbound_messages: out=%#v err=%v query=%s", out, err, gotQuery)
	}
}

func TestWire2AirValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWire2AirTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"StatusMessage":"invalid wire-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wire2air.send_message", Input: map[string]any{"to": "1", "from": "2", "text": "hi"},
		Credentials: wire2AirTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "wire-secret") {
		t.Fatalf("secret leaked or no error: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	for _, input := range []map[string]any{
		{"dateFrom": "2026-01-01"},
		{"dateFrom": "2/1/2026", "dateTo": "1/1/2026"},
		{"dateFrom": "1/1/2026", "dateTo": "3/1/2026"},
	} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wire2air.list_inbound_messages", Input: input, Credentials: wire2AirTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wire2air.send_message", Input: map[string]any{"to": "1"},
		Credentials: wire2AirTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wire2air.send_message", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wire2air.unknown", Credentials: wire2AirTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
