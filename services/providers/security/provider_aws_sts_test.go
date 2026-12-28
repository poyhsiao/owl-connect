package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const awsSTSCredentials = `{"accessKeyId":"AKIA_TEST","secretAccessKey":"aws-secret-key","defaultRoleArn":"arn:aws:iam::123456789012:role/demo"}`

func newAWSSTSTestExecutor(t *testing.T, handler http.HandlerFunc) *awsSTSExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAWSSTSExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestAWSSTSAssumeRole(t *testing.T) {
	t.Parallel()
	executor := newAWSSTSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("authorization"), "AWS4-HMAC-SHA256 ") {
			t.Errorf("method/auth = %s %q", r.Method, r.Header.Get("authorization"))
		}
		if r.Header.Get("x-amz-date") == "" {
			t.Errorf("missing x-amz-date")
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("Action") != "AssumeRole" || r.Form.Get("RoleArn") != "arn:aws:iam::123456789012:role/demo" {
			t.Errorf("form = %v", r.Form)
		}
		_, _ = w.Write([]byte(`<AssumeRoleResponse><AssumeRoleResult><Credentials><AccessKeyId>ASIA_TMP</AccessKeyId><SecretAccessKey>tmp-secret</SecretAccessKey><SessionToken>tmp-token</SessionToken><Expiration>2026-12-27T01:00:00Z</Expiration></Credentials><AssumedRoleUser><Arn>arn:role/session</Arn><AssumedRoleId>AROA:session</AssumedRoleId></AssumedRoleUser></AssumeRoleResult><ResponseMetadata><RequestId>req-1</RequestId></ResponseMetadata></AssumeRoleResponse>`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aws_sts.assume_role", Credentials: awsSTSCredentials})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	record := out.(map[string]any)
	if record["accessKeyId"] != "ASIA_TMP" || record["sessionToken"] != "tmp-token" || record["requestId"] != "req-1" {
		t.Fatalf("output = %#v", record)
	}
}

func TestAWSSTSErrors(t *testing.T) {
	t.Parallel()
	executor := newAWSSTSTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<ErrorResponse><Error><Code>AccessDenied</Code><Message>aws-secret-key rejected</Message></Error></ErrorResponse>`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aws_sts.assume_role", Credentials: awsSTSCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "aws-secret-key") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aws_sts.assume_role"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aws_sts.assume_role", Credentials: `{"accessKeyId":"A","secretAccessKey":"B"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aws_sts.unknown", Credentials: awsSTSCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
