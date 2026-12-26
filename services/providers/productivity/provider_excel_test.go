package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const excelTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newExcelTestExecutor(t *testing.T, handler http.HandlerFunc) *ExcelExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewExcelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestExcelActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "excel.get_range", input: map[string]any{"address": "A1:B2", "columnId": "sample", "itemId": "sample", "tableId": "sample", "worksheetId": "sample"}},
		{action: "excel.get_table_column", input: map[string]any{"address": "A1:B2", "columnId": "sample", "itemId": "sample", "tableId": "sample", "worksheetId": "sample"}},
		{action: "excel.add_table", input: map[string]any{"address": "A1:B2", "columnId": "sample", "hasHeaders": true, "itemId": "sample", "tableId": "sample", "worksheetId": "sample"}},
		{action: "excel.add_table_column", input: map[string]any{"address": "A1:B2", "columnId": "sample", "itemId": "sample", "tableId": "sample", "worksheetId": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newExcelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: excelTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestExcelValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newExcelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "excel.get_range", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "excel.add_table", Credentials: excelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "excel" + ".unknown", Credentials: excelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newExcelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "excel.get_range", Credentials: excelTestCredentials, Input: map[string]any{"address": "A1:B2", "columnId": "sample", "itemId": "sample", "tableId": "sample", "worksheetId": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newExcelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "excel.get_range", Credentials: excelTestCredentials, Input: map[string]any{"address": "A1:B2", "columnId": "sample", "itemId": "sample", "tableId": "sample", "worksheetId": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
