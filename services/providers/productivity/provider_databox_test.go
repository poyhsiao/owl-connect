package productivity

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

const databoxTestCredentials = `{"apiKey":"databox-secret"}`

func newDataboxTestExecutor(t *testing.T, handler http.HandlerFunc) *databoxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDataboxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDataboxActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
		wantField            string
	}{
		{"databox.list_accounts", http.MethodGet, "/v1/accounts", nil, `[{"accountId":"a1"}]`, ""},
		{"databox.create_data_source", http.MethodPost, "/v1/data-sources", map[string]any{"accountId": float64(42), "title": "Src", "timezone": "UTC"}, `{"dataSource":{"id":"ds1","type":"data_source","title":"Src","status":"active"},"requestId":"r1"}`, "dataSource"},
		{"databox.delete_data_source", http.MethodDelete, "/v1/data-sources/ds1", map[string]any{"dataSourceId": "ds1"}, `{"deleted":true}`, ""},
		{"databox.create_dataset", http.MethodPost, "/v1/datasets", map[string]any{"dataSourceId": "ds1", "title": "DS", "primaryKeys": []any{"id"}}, `{"dataset":{"id":"d1"}}`, "dataset"},
		{"databox.delete_dataset", http.MethodDelete, "/v1/datasets/d1", map[string]any{"datasetId": "d1"}, `{"deleted":true}`, ""},
		{"databox.push_dataset_data", http.MethodPost, "/v1/datasets/d1/data", map[string]any{"datasetId": "d1", "records": []any{map[string]any{"v": 1}}}, `{"status":"ok"}`, ""},
		{"databox.get_dataset_ingestion_status", http.MethodGet, "/v1/datasets/d1/ingestions/i1", map[string]any{"datasetId": "d1", "ingestionId": "i1"}, `{"status":"done"}`, ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotBody map[string]any
			executor := newDataboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("x-api-key")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: databoxTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "databox-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if tc.action == "databox.list_accounts" {
				accounts, ok := out.([]any)
				if !ok || len(accounts) != 1 {
					t.Fatalf("payload = %#v", out)
				}
				return
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("payload = %#v", out)
			}
			if tc.wantField != "" && payload[tc.wantField] == nil {
				t.Errorf("payload = %#v", payload)
			}
			if tc.action == "databox.create_data_source" {
				if gotBody["accountId"] != float64(42) {
					t.Errorf("body.accountId = %#v, want 42", gotBody["accountId"])
				}
				if payload["requestId"] != "r1" {
					t.Errorf("requestId = %#v, want r1", payload["requestId"])
				}
			}
		})
	}
}

func TestDataboxFlatResponseRequestID(t *testing.T) {
	t.Parallel()

	executor := newDataboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"d1","title":"DS","status":"active","requestId":"r2"}`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "databox.create_dataset",
		Input:       map[string]any{"dataSourceId": "ds1", "title": "DS", "primaryKeys": []any{"id"}},
		Credentials: databoxTestCredentials,
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := out.(map[string]any)
	if payload["requestId"] != "r2" {
		t.Errorf("requestId = %#v, want r2", payload["requestId"])
	}
	dataset := payload["dataset"].(map[string]any)
	if _, present := dataset["requestId"]; present {
		t.Errorf("requestId leaked into dataset: %#v", dataset)
	}
	if dataset["id"] != "d1" || dataset["title"] != "DS" || dataset["status"] != "active" {
		t.Errorf("dataset = %#v", dataset)
	}
}

func TestDataboxErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDataboxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid databox-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databox.delete_dataset", Input: map[string]any{}, Credentials: databoxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databox.list_accounts", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databox.unknown", Credentials: databoxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "databox.list_accounts", Credentials: databoxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "databox-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
