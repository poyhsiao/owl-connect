package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func fuxinTestServer(t *testing.T, failAuth bool) (*fuxinExecutor, *[]string) {
	t.Helper()
	var paths []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		_ = r.ParseMultipartForm(1 << 20)
		if failAuth {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":600020,"msg":"invalid secret sig"}`))
			return
		}
		switch r.URL.Path {
		case "/file/upload":
			_, _ = w.Write([]byte(`{"code":0,"data":{"filename":"a.pdf","docid":"doc-1","filesize":12}}`))
		case "/task":
			_, _ = w.Write([]byte(`{"code":0,"data":{"taskInfo":{"taskId":"task-9","percentage":100,"docId":"doc-1"}}}`))
		case "/user/stock":
			_, _ = w.Write([]byte(`{"code":0,"data":{"remaining":42}}`))
		case "/document/createFromHtml":
			_, _ = w.Write([]byte(`{"code":0,"data":{"taskInfo":{"taskId":"task-html","percentage":40},"detail":{"checkParams":{"x":1}}}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{"taskInfo":{"taskId":"task-ok","percentage":100}}}`))
		}
	})
	executor := NewFuxinExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	executor.upload = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, _ string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 77, Filename: filename, Size: int64(len(body))}, nil
	}

	return executor, &paths
}

func TestFuxinCustomCredentialActions(t *testing.T) {
	t.Parallel()
	executor, paths := fuxinTestServer(t, false)
	credentials := `{"clientId":"client-1","secret":"topsecret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "fuxin.upload_file",
		Input:       map[string]any{"file": map[string]any{"url": "https://example.test/a.pdf"}},
		Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["docId"] != "doc-1" || out.(map[string]any)["fileSize"].(int) != 12 {
		t.Fatalf("upload_file = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "fuxin.create_pdf_from_html",
		Input:       map[string]any{"file": map[string]any{"url": "https://example.test/page.html"}},
		Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["taskId"] != "task-html" {
		t.Fatalf("create_pdf_from_html = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "fuxin.get_task",
		Input:       map[string]any{"taskId": "task-9"},
		Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["isRunning"] != false {
		t.Fatalf("get_task = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "fuxin.get_user_stock",
		Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["data"].(map[string]any)["remaining"] != float64(42) {
		t.Fatalf("get_user_stock = %#v, %v", out, err)
	}
	if !strings.Contains(strings.Join(*paths, ","), "POST /document/createFromHtml") {
		t.Fatalf("paths = %v", *paths)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fuxin.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fuxin.get_task", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	for _, bad := range []string{"", "not-json", `{"clientId":"only-id"}`, `{"clientId":"a","secret":""}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "fuxin.get_user_stock", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestFuxinUpstreamErrorRedaction(t *testing.T) {
	t.Parallel()
	executor, _ := fuxinTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fuxin.get_user_stock",
		Credentials: `{"clientId":"client-1","secret":"topsecret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("upstream error/redaction failed: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
