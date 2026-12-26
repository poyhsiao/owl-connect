package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	"io"
)

func newGristTestExecutor(t *testing.T, handler http.HandlerFunc) (*gristExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGristExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGristActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotPath, gotBody string
	executor, credentials := newGristTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.EscapedPath()
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/delete") {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if r.Method == http.MethodPatch {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`[1]`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "grist.add_records",
		Input:       map[string]any{"docId": "d/1", "tableId": "Table1", "records": []any{map[string]any{"fields": map[string]any{"Name": "A"}}}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("add_records: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotPath != "/docs/d%2F1/tables/Table1/records" {
		t.Fatalf("auth=%q path=%q", gotAuth, gotPath)
	}
	if gotBody != `{"records":[{"fields":{"Name":"A"}}]}` {
		t.Fatalf("body = %s", gotBody)
	}
	if out.(map[string]any)["records"].([]any)[0].(map[string]any)["id"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}
	delOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "grist.delete_records",
		Input:       map[string]any{"docId": "d1", "tableId": "Table1", "rowIds": []any{float64(3), float64(4)}},
		Credentials: credentials,
	})
	if err != nil || gotBody != `[3,4]` || delOut.(map[string]any)["ok"] != true {
		t.Fatalf("delete_records: body=%s out=%#v err=%v", gotBody, delOut, err)
	}
}

func TestGristValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGristTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "grist.add_records", Input: map[string]any{"docId": "d1", "tableId": "Table1", "records": []any{map[string]any{"fields": map[string]any{"Name": "A"}}}}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "grist.delete_records", Input: map[string]any{"docId": "d1", "tableId": "T", "rowIds": []any{}}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "grist.add_records", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "grist.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
