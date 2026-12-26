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

func iyunbiaoTestServer(t *testing.T, failLogin bool) (*iyunbiaoExecutor, *[]string) {
	t.Helper()
	var seen []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("x-eversheet-application-name") != "demo" || r.Header.Get("x-eversheet-request-sign") == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"Exception":{"code":401}}`))
			return
		}
		if r.URL.Path == "/login" {
			if failLogin {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"Exception":{"code":1001}}`))
				return
			}
			_, _ = w.Write([]byte(`{"token":"session-secret"}`))
			return
		}
		if r.Header.Get("x-eversheet-session-token") != "session-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/file") || strings.HasSuffix(r.URL.Path, "/fileBox") || strings.Contains(r.URL.Path, "/fileBox/") || strings.Contains(r.URL.Path, "/file/") {
			if r.Method == http.MethodPost {
				_, _ = w.Write([]byte(`{"objectId":42,"fileId":"cloud-1"}`))
				return
			}
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.4 fake"))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":["row-1"]}`))
	})
	executor := NewIyunbiaoExecutor(
		func(_ context.Context, _ *models.RuntimeToken, _ int64) (*models.FileRecord, []byte, error) {
			return &models.FileRecord{ID: 3, Filename: "in.pdf"}, []byte("%PDF-1.4 input"), nil
		},
		func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, _ string) (*models.FileRecord, error) {
			return &models.FileRecord{ID: 9, Filename: filename, Size: int64(len(body))}, nil
		},
	)
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor, &seen
}

func TestIyunbiaoCustomCredentialActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	executor, seen := iyunbiaoTestServer(t, false)
	credentials := `{"instanceUrl":"http://127.0.0.1:9999","spaceId":"1538136","appName":"demo","appKey":"app-key","account":"alice","password":"pw"}`
	ctx := context.Background()
	token := &models.RuntimeToken{}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"iyunbiao.list_users", nil},
		{"iyunbiao.list_roles", map[string]any{"query": map[string]any{"page": 1}}},
		{"iyunbiao.get_user", map[string]any{"objectId": "u1"}},
		{"iyunbiao.get_role", map[string]any{"objectId": "r1"}},
		{"iyunbiao.save_user", map[string]any{"user": map[string]any{"objectId": "u1", "password": "0123456789abcdef0123456789abcdef"}}},
		{"iyunbiao.save_role", map[string]any{"role": map[string]any{"objectId": "r1"}}},
		{"iyunbiao.list_templates", nil},
		{"iyunbiao.get_template_structure", map[string]any{"templateName": "orders"}},
		{"iyunbiao.get_form", map[string]any{"templateName": "orders", "objectId": "f1"}},
		{"iyunbiao.query_forms", map[string]any{"templateName": "orders", "query": map[string]any{"a": 1}}},
		{"iyunbiao.save_form", map[string]any{"templateName": "orders", "form": map[string]any{"x": 1}}},
		{"iyunbiao.batch_save_forms", map[string]any{"templateName": "orders", "forms": []any{map[string]any{"x": 1}}}},
		{"iyunbiao.query_detail_rows", map[string]any{"templateName": "orders", "detailTableName": "lines", "query": map[string]any{}}},
		{"iyunbiao.query_template_interface", map[string]any{"templateName": "orders", "interfaceName": "byId"}},
		{"iyunbiao.query_global_interface", map[string]any{"interfaceName": "all"}},
		{"iyunbiao.upload_attachment", map[string]any{"templateName": "orders", "fileName": "a.pdf", "fileType": "pdf", "file": map[string]any{"fileId": "3"}}},
		{"iyunbiao.upload_cloud_file", map[string]any{"templateName": "orders", "fileName": "a.pdf", "fileType": "pdf", "file": map[string]any{"fileId": "3"}}},
		{"iyunbiao.download_attachment", map[string]any{"templateName": "orders", "fileName": "a.pdf", "fileId": "7"}},
		{"iyunbiao.download_cloud_file", map[string]any{"templateName": "orders", "fileName": "a.pdf", "fileId": "f9"}},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: credentials, Token: token})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if tc.action == "iyunbiao.get_user" && out.(map[string]any)["user"] == nil {
			t.Fatalf("get_user = %#v", out)
		}
	}
	if len(*seen) != 19*2 || !strings.Contains(strings.Join(*seen, ","), "POST /login") {
		t.Fatalf("seen = %v", *seen)
	}
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "iyunbiao.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, bad := range []string{
		"", "not-json", `{"instanceUrl":"http://host/path","spaceId":"12","appName":"a","appKey":"k","account":"u"}`,
		`{"instanceUrl":"http://host","spaceId":"12x","appName":"a","appKey":"k","account":"u"}`,
		`{"instanceUrl":"http://host","spaceId":"12","appName":"a","appKey":"","account":"u"}`,
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "iyunbiao.list_templates", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestIyunbiaoUpstreamErrorRedaction(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "1")
	executor, _ := iyunbiaoTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "iyunbiao.list_templates",
		Credentials: `{"instanceUrl":"http://127.0.0.1:9999","spaceId":"1538136","appName":"demo","appKey":"secret-key","account":"alice"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("upstream error/redaction failed: %v", err)
	}
}
