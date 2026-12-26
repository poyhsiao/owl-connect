package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const keenIoTestCredentials = `{"apiKey":"secret","projectId":"p1"}`

func newKeenIoTestExecutor(t *testing.T, handler http.HandlerFunc) *KeenIoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &KeenIoExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestKeenIoActions(t *testing.T) {
	t.Parallel()

	executor := newKeenIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "secret" {
			t.Errorf("Authorization = %q", got)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		switch r.URL.Path {
		case "/projects/p1/events/purchases":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["price"] != float64(10) {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"created":true}`))
		case "/projects/p1/queries/count", "/projects/p1/queries/sum":
			_, _ = w.Write([]byte(`{"result":5}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "keen_io.add_event", Credentials: keenIoTestCredentials,
		Input: map[string]any{"eventCollection": "purchases", "event": map[string]any{"price": 10}},
	})
	if err != nil || out.(map[string]any)["created"] != true {
		t.Fatalf("add_event = %#v, %v", out, err)
	}
	for _, action := range []string{"keen_io.query_count", "keen_io.query_sum"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: keenIoTestCredentials,
			Input: map[string]any{
				"eventCollection": "purchases", "timeframe": "this_7_days", "targetProperty": "price",
			},
		})
		if err != nil || out.(map[string]any)["result"] != float64(5) {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
}

func TestKeenIoValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newKeenIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"secret rejected"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "keen_io.add_event", Credentials: keenIoTestCredentials},
		{ActionID: "keen_io.query_count", Credentials: keenIoTestCredentials, Input: map[string]any{"eventCollection": "purchases"}},
		{ActionID: "keen_io.query_sum", Credentials: keenIoTestCredentials, Input: map[string]any{"eventCollection": "purchases", "timeframe": "today"}},
		{ActionID: "keen_io.query_count", Credentials: keenIoTestCredentials, Input: map[string]any{
			"eventCollection": "purchases", "timeframe": "today", "filters": []any{"bad"},
		}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":"secret"}`, `{"apiKey":"","projectId":"p1"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "keen_io.query_count", Credentials: credentials,
			Input: map[string]any{"eventCollection": "purchases", "timeframe": "today"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "keen_io.query_count", Credentials: keenIoTestCredentials,
		Input: map[string]any{"eventCollection": "purchases", "timeframe": "today"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "keen_io.unknown", Credentials: keenIoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
