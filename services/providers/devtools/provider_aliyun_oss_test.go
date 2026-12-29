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

const aliyunOSSCredentials = `{"accessKeyId":"LTAI_OSS","accessKeySecret":"oss-secret-value","endpoint":"oss-cn-hangzhou.aliyuncs.com","bucket":"demo-bucket"}`

func newAliyunOSSTestExecutor(t *testing.T, handler http.HandlerFunc) *aliyunOSSExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAliyunOSSExecutor(func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mime string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 42, Filename: filename, Size: int64(len(body)), Mime: &mime}, nil
	})
	executor.client, executor.endpoint = server.Client(), server.URL
	return executor
}

func TestAliyunOSSActions(t *testing.T) {
	t.Parallel()
	executor := newAliyunOSSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("authorization"), "OSS LTAI_OSS:") {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.Query().Get("list-type") == "2":
			_, _ = w.Write([]byte(`{"objects":[{"name":"a.txt","size":5,"etag":"\"etag\""}],"prefixes":["dir/"],"keyCount":1,"isTruncated":false}`))
		case r.Method == http.MethodGet && r.URL.Path == "/":
			_, _ = w.Write([]byte(`{"buckets":[{"name":"demo-bucket","region":"oss-cn-hangzhou"}],"isTruncated":false}`))
		case r.Method == http.MethodHead:
			w.Header().Set("etag", `"head-etag"`)
			w.Header().Set("content-length", "7")
			w.Header().Set("x-oss-meta-owner", "alice")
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
	token := &models.RuntimeToken{}
	input := map[string]any{}

	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.list_buckets", Credentials: aliyunOSSCredentials, Input: input}); err != nil || len(out.(map[string]any)["buckets"].([]any)) != 1 {
		t.Fatalf("list_buckets = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.list_objects", Credentials: aliyunOSSCredentials, Input: input}); err != nil || out.(map[string]any)["keyCount"].(int) != 1 {
		t.Fatalf("list_objects = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.head_object", Credentials: aliyunOSSCredentials, Input: map[string]any{"objectKey": "a.txt"}}); err != nil {
		t.Fatalf("head_object: %v", err)
	} else if metadata := out.(map[string]any)["object"].(map[string]any); metadata["contentLength"].(int) != 7 {
		t.Fatalf("head_object = %#v", metadata)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.download_object", Credentials: aliyunOSSCredentials, Token: token, Input: map[string]any{"objectKey": "a.txt"}}); err != nil || out.(map[string]any)["sizeBytes"].(int) != 7 {
		t.Fatalf("download_object = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.put_object", Credentials: aliyunOSSCredentials, Input: map[string]any{"objectKey": "a.txt", "contentText": "hello"}}); err != nil || out.(map[string]any)["etag"] != `"put-etag"` {
		t.Fatalf("put_object = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.delete_object", Credentials: aliyunOSSCredentials, Input: map[string]any{"objectKey": "a.txt"}}); err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_object = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.generate_presigned_url", Credentials: aliyunOSSCredentials, Input: map[string]any{"objectKey": "a.txt"}}); err != nil || !strings.Contains(out.(map[string]any)["url"].(string), "signature=") {
		t.Fatalf("generate_presigned_url = %#v, %v", out, err)
	}
}

func TestAliyunOSSErrors(t *testing.T) {
	t.Parallel()
	executor := newAliyunOSSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code><Message>oss-secret-value rejected</Message></Error>`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.list_buckets", Credentials: aliyunOSSCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "oss-secret-value") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.list_buckets"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.put_object", Credentials: aliyunOSSCredentials, Input: map[string]any{"objectKey": "a"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_oss.unknown", Credentials: aliyunOSSCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
