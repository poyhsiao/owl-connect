package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func kingdeeTestServer(t *testing.T, failLogin bool) (*kingdeeExecutor, *[]string) {
	t.Helper()
	var seen []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if strings.HasSuffix(r.URL.Path, kingdeeLoginEndpoint) {
			if failLogin {
				_, _ = w.Write([]byte(`{"IsSuccessByAPI":false,"Message":"invalid appSecret"}`))
				return
			}
			_, _ = w.Write([]byte(`{"IsSuccessByAPI":true,"KDSVCSessionId":"session-xyz"}`))
			return
		}
		if r.Header.Get("kdservice-sessionid") != "session-xyz" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "ExecuteBillQuery") {
			_, _ = w.Write([]byte(`[["E1","Alice"]]`))
			return
		}
		if strings.Contains(r.URL.Path, "View") {
			_, _ = w.Write([]byte(`{"Result":{"ResponseStatus":{"IsSuccess":true},"Result":{"Id":"E1"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"Result":{"ResponseStatus":{"IsSuccess":true,"SuccessEntitys":[{"Id":1}]}}}`))
	})
	executor := NewKingdeeExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()

	return executor, &seen
}

func TestKingdeeCustomCredentialActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	executor, seen := kingdeeTestServer(t, false)
	credentials := `{"baseUrl":"https://erp.example.com/k3cloud/","dataCenterId":"dc-1","username":"integration","applicationId":"app-1","applicationSecret":"secret-xyz"}`
	ctx := context.Background()
	data := map[string]any{"FieldKeys": "FNumber,FName", "FormId": "BD_Customer"}

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kingdee.query_records", Input: map[string]any{"formId": "BD_Customer", "data": data}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["fieldKeys"].([]string)[0] != "FNumber" {
		t.Fatalf("query_records = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kingdee.get_record", Input: map[string]any{"formId": "BD_Customer", "data": map[string]any{"Id": "E1"}}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["record"].(map[string]any)["Id"] != "E1" {
		t.Fatalf("get_record = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kingdee.save_record", Input: map[string]any{"formId": "BD_Customer", "data": map[string]any{"FName": "A"}}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["success"] != true {
		t.Fatalf("save_record = %#v, %v", out, err)
	}
	for _, action := range []string{"kingdee.batch_save_records", "kingdee.draft_record", "kingdee.query_report", "kingdee.allocate_records"} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: map[string]any{"formId": "BD_Customer", "data": data}, Credentials: credentials}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	for _, action := range []string{"kingdee.submit_records", "kingdee.audit_records", "kingdee.unaudit_records", "kingdee.delete_records"} {
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{"formId": "BD_Customer", "data": map[string]any{"Ids": []any{"1"}}}, Credentials: credentials,
		}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "kingdee.push_records", Input: map[string]any{"formId": "BD_Customer", "data": map[string]any{"Ids": []any{"1"}, "RuleId": "r1"}}, Credentials: credentials,
	}); err != nil {
		t.Fatalf("push_records: %v", err)
	}
	if !strings.Contains(strings.Join(*seen, ","), "POST /"+kingdeeLoginEndpoint) {
		t.Fatalf("seen = %v", *seen)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kingdee.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kingdee.get_record", Input: map[string]any{"formId": "BD_Customer", "data": map[string]any{}}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	for _, bad := range []string{"", "not-json", `{"dataCenterId":"dc-1"}`, `{"baseUrl":"https://open.kingdee.com/","dataCenterId":"dc-1","username":"u","applicationId":"a","applicationSecret":"s"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kingdee.query_records", Input: map[string]any{"formId": "F", "data": data}, Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestKingdeeLoginErrorRedaction(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	executor, _ := kingdeeTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kingdee.query_records",
		Input:       map[string]any{"formId": "BD_Customer", "data": map[string]any{"FieldKeys": "FNumber"}},
		Credentials: `{"baseUrl":"https://erp.example.com/k3cloud/","dataCenterId":"dc-1","username":"integration","applicationId":"app-1","applicationSecret":"secret-xyz"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret-xyz") {
		t.Fatalf("login error/redaction failed: %v", err)
	}
}
