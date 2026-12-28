package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const awsS3Credentials = `{"accessKeyId":"AKIA_S3","secretAccessKey":"s3-secret-value","region":"us-east-1","bucket":"demo-bucket"}`

func newAWSS3TestExecutor(t *testing.T, handler http.HandlerFunc) *awsS3Executor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAWSS3Executor(func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mime string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 77, Filename: filename, Size: int64(len(body)), Mime: &mime}, nil
	})
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func TestAWSS3Actions(t *testing.T) {
	t.Parallel()
	executor := newAWSS3TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/demo-bucket")
		if r.URL.Path == "" {
			r.URL.Path = "/"
		}
		if !strings.HasPrefix(r.Header.Get("authorization"), "AWS4-HMAC-SHA256 ") {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.Query().Get("list-type") == "2":
			_, _ = w.Write([]byte(`<ListBucketResult><Contents><Key>a.txt</Key><LastModified>2026-01-01</LastModified><ETag>"etag"</ETag><Size>5</Size></Contents><KeyCount>1</KeyCount><IsTruncated>false</IsTruncated></ListBucketResult>`))
		case r.Method == http.MethodGet && r.URL.Path == "/":
			_, _ = w.Write([]byte(`<ListAllMyBucketsResult><Owner><ID>owner</ID><DisplayName>alice</DisplayName></Owner><Buckets><Bucket><Name>demo-bucket</Name><CreationDate>2026-01-01</CreationDate></Bucket></Buckets></ListAllMyBucketsResult>`))
		case r.Method == http.MethodHead:
			w.Header().Set("etag", `"head-etag"`)
			w.Header().Set("content-length", "7")
			w.Header().Set("x-amz-meta-owner", "alice")
		case r.Method == http.MethodGet:
			w.Header().Set("content-type", "text/plain")
			_, _ = w.Write([]byte("content"))
		case r.Method == http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if string(body) != "hello" {
				t.Errorf("put body = %q", body)
			}
			w.Header().Set("etag", `"put-etag"`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	ctx := context.Background()
	input := map[string]any{}

	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.list_buckets", Credentials: awsS3Credentials, Input: input}); err != nil || len(out.(map[string]any)["buckets"].([]any)) != 1 {
		t.Fatalf("list_buckets = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.list_objects", Credentials: awsS3Credentials, Input: input}); err != nil || out.(map[string]any)["keyCount"].(int) != 1 {
		t.Fatalf("list_objects = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.head_object", Credentials: awsS3Credentials, Input: map[string]any{"objectKey": "a.txt"}}); err != nil || out.(map[string]any)["object"].(map[string]any)["contentLength"].(int64) != 7 {
		t.Fatalf("head_object = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.download_object", Credentials: awsS3Credentials, Token: &models.RuntimeToken{}, Input: map[string]any{"objectKey": "a.txt"}}); err != nil || out.(map[string]any)["sizeBytes"].(int) != 7 {
		t.Fatalf("download_object = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.put_object", Credentials: awsS3Credentials, Input: map[string]any{"objectKey": "a.txt", "contentText": "hello"}}); err != nil || out.(map[string]any)["etag"] != `"put-etag"` {
		t.Fatalf("put_object = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.delete_object", Credentials: awsS3Credentials, Input: map[string]any{"objectKey": "a.txt"}}); err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_object = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.generate_presigned_url", Credentials: awsS3Credentials, Input: map[string]any{"objectKey": "a.txt"}}); err != nil || !strings.Contains(out.(map[string]any)["url"].(string), "X-Amz-Signature=") {
		t.Fatalf("generate_presigned_url = %#v, %v", out, err)
	}
}

func TestAWSS3Errors(t *testing.T) {
	t.Parallel()
	executor := newAWSS3TestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code><Message>s3-secret-value rejected</Message></Error>`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.list_buckets", Credentials: awsS3Credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "s3-secret-value") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.list_buckets"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.put_object", Credentials: awsS3Credentials, Input: map[string]any{"objectKey": "a"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aws_s3.unknown", Credentials: awsS3Credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
