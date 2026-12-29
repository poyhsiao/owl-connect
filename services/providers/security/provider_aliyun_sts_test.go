package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aliyunSTSCredentials = `{"accessKeyId":"LTAI_STS","accessKeySecret":"sts-secret-value","defaultRoleArn":"acs:ram::123:role/demo"}`

func newAliyunSTSTestExecutor(t *testing.T, handler http.HandlerFunc) *aliyunSTSExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAliyunSTSExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestAliyunSTSAssumeRole(t *testing.T) {
	t.Parallel()
	executor := newAliyunSTSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("content-type") != "application/x-www-form-urlencoded" {
			t.Errorf("method/content-type = %s %s", r.Method, r.Header.Get("content-type"))
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("Action") != "AssumeRole" || r.Form.Get("RoleArn") != "acs:ram::123:role/demo" || r.Form.Get("Signature") == "" {
			t.Errorf("form = %v", r.Form)
		}
		_, _ = w.Write([]byte(`{"Credentials":{"AccessKeyId":"STS_TMP","AccessKeySecret":"tmp-secret","SecurityToken":"token","Expiration":"2026-12-27T00:00:00Z"},"AssumedRoleUser":{"Arn":"acs:ram::123:role/demo/session","AssumedRoleId":"id"},"RequestId":"req-1"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aliyun_sts.assume_role", Credentials: aliyunSTSCredentials,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	record := out.(map[string]any)
	if record["accessKeyId"] != "STS_TMP" || record["securityToken"] != "token" || record["requestId"] != "req-1" {
		t.Fatalf("output = %#v", record)
	}
}

func TestAliyunSTSErrors(t *testing.T) {
	t.Parallel()
	executor := newAliyunSTSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"Code":"InvalidAccessKeyId","Message":"sts-secret-value invalid"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aliyun_sts.assume_role", Credentials: aliyunSTSCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "sts-secret-value") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aliyun_sts.assume_role"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aliyun_sts.unknown", Credentials: aliyunSTSCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
