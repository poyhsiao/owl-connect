package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aliyunACKCredentials = `{"accessKeyId":"LTAI_TEST","accessKeySecret":"ack-secret-value"}`

func newAliyunACKTestExecutor(t *testing.T, handler http.HandlerFunc) *aliyunACKExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAliyunACKExecutor()
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func TestAliyunACKGetTemporaryKubeconfig(t *testing.T) {
	t.Parallel()
	executor := newAliyunACKTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/k8s/c-123/user_config" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("TemporaryDurationMinutes"); got != "60" {
			t.Errorf("duration = %q", got)
		}
		if r.URL.Query().Get("PrivateIpAddress") != "true" || r.Header.Get("x-acs-action") != "DescribeClusterUserKubeconfig" {
			t.Errorf("query/headers = %v %v", r.URL.Query(), r.Header)
		}
		if !strings.HasPrefix(r.Header.Get("authorization"), "ACS3-HMAC-SHA256 Credential=LTAI_TEST,") {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"config":"apiVersion: v1","expiration":"2026-12-27T00:00:00Z"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aliyun_ack.get_temporary_kubeconfig",
		Credentials: aliyunACKCredentials,
		Input: map[string]any{
			"clusterId":                "c-123",
			"regionId":                 "cn-hangzhou",
			"temporaryDurationMinutes": 60.0,
			"privateIpAddress":         true,
		},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	record := out.(map[string]any)
	if record["config"] != "apiVersion: v1" || record["expiration"] != "2026-12-27T00:00:00Z" {
		t.Fatalf("output = %#v", record)
	}
}

func TestAliyunACKErrors(t *testing.T) {
	t.Parallel()
	executor := newAliyunACKTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"Code":"Forbidden","Message":"ack-secret-value denied"}`))
	})
	input := map[string]any{"clusterId": "c-123", "regionId": "cn-hangzhou", "temporaryDurationMinutes": 60.0}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aliyun_ack.get_temporary_kubeconfig", Credentials: aliyunACKCredentials, Input: input,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "ack-secret-value") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aliyun_ack.get_temporary_kubeconfig"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aliyun_ack.get_temporary_kubeconfig", Credentials: aliyunACKCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aliyun_ack.unknown", Credentials: aliyunACKCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
