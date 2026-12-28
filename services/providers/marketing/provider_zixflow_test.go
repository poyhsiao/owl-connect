package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zixflowTestCredentials = `{"apiKey":"test-secret"}`

func newZixflowTestExecutor(t *testing.T, handler http.HandlerFunc) *ZixflowExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZixflowExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZixflowActions(t *testing.T) {
	t.Parallel()
	executor := newZixflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-secret" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/collections":
			_, _ = w.Write([]byte(`{"status":true,"message":"ok","data":[{"_id":"c1"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/collection-records/c1":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["email"] != "a@example.com" {
				t.Errorf("create body = %v, err = %v", body, err)
			}
			_, _ = w.Write([]byte(`{"status":true,"_id":"r1","data":{"email":"a@example.com"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/collection-records/c1/query":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["limit"] != float64(10) {
				t.Errorf("query body = %v, err = %v", body, err)
			}
			_, _ = w.Write([]byte(`{"status":true,"data":[{"_id":"r1"}]}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/collection-records/c1/r1":
			_, _ = w.Write([]byte(`{"status":true,"message":"deleted"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		check  func(t *testing.T, out any)
	}{
		{"zixflow.list_collections", nil, func(t *testing.T, out any) {
			record := out.(map[string]any)
			if items, ok := record["collections"].([]any); !ok || len(items) != 1 {
				t.Fatalf("collections = %v", record["collections"])
			}
		}},
		{"zixflow.create_collection_record", map[string]any{"collectionId": "c1", "record": map[string]any{"email": "a@example.com"}}, func(t *testing.T, out any) {
			record := out.(map[string]any)
			if record["recordId"] != "r1" {
				t.Fatalf("recordId = %v", record["recordId"])
			}
		}},
		{"zixflow.query_collection_records", map[string]any{"collectionId": "c1", "limit": 10, "offset": 0}, func(t *testing.T, out any) {
			record := out.(map[string]any)
			if items, ok := record["records"].([]any); !ok || len(items) != 1 {
				t.Fatalf("records = %v", record["records"])
			}
		}},
		{"zixflow.delete_collection_record", map[string]any{"collectionId": "c1", "recordId": "r1"}, func(t *testing.T, out any) {
			record := out.(map[string]any)
			if record["message"] != "deleted" {
				t.Fatalf("message = %v", record["message"])
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: zixflowTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out)
		})
	}
}

func TestZixflowValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZixflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"status":true,"data":[]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zixflow.list_collections", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zixflow.get_collection", Credentials: zixflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zixflow.create_collection_record", Credentials: zixflowTestCredentials, Input: map[string]any{"collectionId": "c1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zixflow.unknown", Credentials: zixflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	failed := newZixflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"status":false,"message":"test-secret rejected"}`))
	})
	_, err = failed.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zixflow.list_collections", Credentials: zixflowTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	limited := newZixflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zixflow.list_collections", Credentials: zixflowTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newZixflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zixflow.list_collections", Credentials: zixflowTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
