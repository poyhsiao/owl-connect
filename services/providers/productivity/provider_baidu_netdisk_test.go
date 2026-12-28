package productivity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers/providertest"
)

const baiduNetdiskTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newBaiduNetdiskTestExecutor(t *testing.T, rest http.Handler, mcpHandler http.Handler) *baiduNetdiskExecutor {
	t.Helper()
	restServer := httptest.NewServer(rest)
	t.Cleanup(restServer.Close)
	mcpServer := httptest.NewServer(mcpHandler)
	t.Cleanup(mcpServer.Close)
	executor := NewBaiduNetdiskExecutor()
	executor.client, executor.baseURL, executor.mcpEndpoint = restServer.Client(), restServer.URL, mcpServer.URL
	return executor
}

func TestBaiduNetdiskRESTActions(t *testing.T) {
	t.Parallel()

	var gotAuthorization, gotPath, gotQuery string
	executor := newBaiduNetdiskTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/rest/2.0/xpan/nas" && r.URL.Query().Get("method") == "uinfo":
			_, _ = w.Write([]byte(`{"uk":12345,"netdisk_name":"alice","vip_type":"2"}`))
		case r.URL.Path == "/api/quota":
			_, _ = w.Write([]byte(`{"total":1000,"used":400,"free":600,"expire":true}`))
		case r.URL.Path == "/rest/2.0/xpan/file" && r.URL.Query().Get("method") == "create":
			_ = r.ParseForm()
			if r.Form.Get("isdir") != "1" || r.Form.Get("path") != "/docs/folder" {
				t.Errorf("create form = %v", r.Form)
			}
			_, _ = w.Write([]byte(`{"path":"/docs/folder","fs_id":99,"ctime":1700000000}`))
		case r.URL.Path == "/rest/2.0/xpan/multimedia" && r.URL.Query().Get("method") == "filemetas":
			_, _ = w.Write([]byte(`{"list":[{"fs_id":77,"filename":"a.txt","size":12,"dlink":"https://d.pcs.baidu.com/file?access_token=test-secret"}]}`))
		default:
			t.Errorf("unexpected REST request: %s?%s", r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
		}
	}), http.NotFoundHandler())

	cases := []struct {
		action string
		input  map[string]any
		check  func(*testing.T, map[string]any)
	}{
		{action: "get_current_account", input: map[string]any{}, check: func(t *testing.T, m map[string]any) {
			if m["accountId"] != "12345" || m["accountLabel"] != "alice" || m["membership"] != "2" {
				t.Fatalf("account = %#v", m)
			}
		}},
		{action: "get_quota", input: map[string]any{}, check: func(t *testing.T, m map[string]any) {
			if m["totalBytes"] != int64(1000) || m["usedBytes"] != int64(400) || m["remainingBytes"] != int64(600) {
				t.Fatalf("quota = %#v", m)
			}
		}},
		{action: "create_folder", input: map[string]any{"path": "/docs/folder", "conflictStrategy": "rename"}, check: func(t *testing.T, m map[string]any) {
			if m["id"] != "99" || m["path"] != "/docs/folder" || m["kind"] != "folder" {
				t.Fatalf("folder = %#v", m)
			}
		}},
		{action: "download_file", input: map[string]any{"fsId": "77"}, check: func(t *testing.T, m map[string]any) {
			if m["fileId"] != "77" || m["name"] != "a.txt" || strings.Contains(m["downloadUrl"].(string), "test-secret") {
				t.Fatalf("download = %#v", m)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "baidu_netdisk." + tc.action, Credentials: baiduNetdiskTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			tc.check(t, record)
			if gotAuthorization != "Bearer test-secret" || gotPath == "" || gotQuery == "" {
				t.Fatalf("auth=%q path=%q query=%q", gotAuthorization, gotPath, gotQuery)
			}
		})
	}
}

func TestBaiduNetdiskMCPActions(t *testing.T) {
	t.Parallel()

	var gotAuthorization string
	fake := mcp.NewServer(&mcp.Implementation{Name: "fake-baidu-mcp", Version: "1.0"}, nil)
	for _, name := range []string{"file_list", "file_doc_list", "file_image_list", "file_video_list", "file_keyword_search", "file_copy"} {
		toolName := name
		fake.AddTool(&mcp.Tool{Name: toolName, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{
					Text: `{"errno":0,"tool":"` + toolName + `","list":[]}`,
				}}}, nil
			})
	}
	mcpHandler := mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return fake }, nil)

	executor := newBaiduNetdiskTestExecutor(t, http.NotFoundHandler(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		mcpHandler.ServeHTTP(w, r)
	}))

	cases := []struct {
		action string
		input  map[string]any
		tool   string
	}{
		{action: "list_files", input: map[string]any{"path": "/docs", "type": "document", "page": 1}, tool: "file_doc_list"},
		{action: "search_files", input: map[string]any{"path": "/docs", "query": "x"}, tool: "file_keyword_search"},
		{action: "copy", input: map[string]any{"sourcePath": "/docs/a.txt", "destinationDirectoryPath": "/other"}, tool: "file_copy"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "baidu_netdisk." + tc.action, Credentials: baiduNetdiskTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["tool"] != tc.tool {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if gotAuthorization != "Bearer test-secret" {
				t.Fatalf("authorization = %q", gotAuthorization)
			}
		})
	}
}

func TestBaiduNetdiskValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newBaiduNetdiskTestExecutor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if strings.Contains(r.URL.RawQuery, "uinfo") {
			_, _ = w.Write([]byte(`{"errno":-101,"error_msg":"invalid test-secret token"}`))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error_msg":"test-secret upstream failed"}`))
	}), http.NotFoundHandler())

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "baidu_netdisk.get_current_account", Credentials: "bad",
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	err = nil
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "baidu_netdisk.get_current_account", Credentials: baiduNetdiskTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("credential error = %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "baidu_netdisk.create_folder", Credentials: baiduNetdiskTestCredentials,
		Input: map[string]any{"path": "/docs/../escape"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "baidu_netdisk.upload_file_from_url", Credentials: baiduNetdiskTestCredentials,
		Input: map[string]any{"fileUrl": "ftp://example.com/a.txt", "destinationPath": "/a.txt"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "baidu_netdisk.unknown", Credentials: baiduNetdiskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "baidu_netdisk.create_folder", Credentials: baiduNetdiskTestCredentials,
		Input: map[string]any{"path": "/docs/new"},
	})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("upstream error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
