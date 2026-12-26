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

func TestKnackExecutorRecords(t *testing.T) {
	t.Parallel()
	const key = "knack-secret-123"
	var requests []string
	status := http.StatusOK
	body := `{"records":[{"id":"r1","field_1":"A"}],"current_page":1,"total_pages":2,"total_records":12}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("x-knack-application-id")+" "+r.Header.Get("x-knack-rest-api-key")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKnackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `","appId":"app-42"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knack.list_records",
		Credentials: credentials,
		Input:       map[string]any{"objectKey": "object_1", "page": float64(1), "rowsPerPage": float64(25)},
	})
	if err != nil {
		t.Fatalf("list_records: %v", err)
	}
	record := out.(map[string]any)
	if len(record["records"].([]any)) != 1 || record["totalRecords"] != float64(12) {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[0], "GET /objects/object_1/records?") || !strings.Contains(requests[0], "rows_per_page=25") ||
		!strings.Contains(requests[0], "app-42 "+key) {
		t.Fatalf("list_records request = %q", requests[0])
	}

	body = `{"id":"r1","field_1":"A"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knack.get_record",
		Credentials: credentials,
		Input:       map[string]any{"objectKey": "object_1", "recordId": "r1"},
	})
	if err != nil {
		t.Fatalf("get_record: %v", err)
	}
	if record := out.(map[string]any); record["record"].(map[string]any)["id"] != "r1" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knack.create_record",
		Credentials: credentials,
		Input:       map[string]any{"objectKey": "object_1", "record": map[string]any{"field_1": "B"}},
	}); err != nil {
		t.Fatalf("create_record: %v", err)
	}
	if !strings.Contains(requests[2], `POST /objects/object_1/records app-42 `+key+` {"field_1":"B"}`) {
		t.Fatalf("create_record request = %q", requests[2])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knack.update_record",
		Credentials: credentials,
		Input:       map[string]any{"objectKey": "object_1", "recordId": "r1", "record": map[string]any{"field_1": "C"}},
	}); err != nil {
		t.Fatalf("update_record: %v", err)
	}
	if !strings.Contains(requests[3], "PUT /objects/object_1/records/r1") {
		t.Fatalf("update_record request = %q", requests[3])
	}

	body = ""
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knack.delete_record",
		Credentials: credentials,
		Input:       map[string]any{"objectKey": "object_1", "recordId": "r1"},
	})
	if err != nil {
		t.Fatalf("delete_record: %v", err)
	}
	if record := out.(map[string]any); record["deleted"] != true {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knack.list_records", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knack.get_record", Credentials: `{"apiKey":"` + key + `"}`, Input: map[string]any{"objectKey": "object_1", "recordId": "r1"}})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knack.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "knack.list_records", Credentials: credentials, Input: map[string]any{"objectKey": "object_1"},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "knack.list_records", Credentials: credentials, Input: map[string]any{"objectKey": "object_1"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
