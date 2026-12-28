package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func serverURL(_ http.ResponseWriter, r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

const imaTestCredentials = `{"clientId":"test-client","apiKey":"test-api-key"}`

func newImaTestExecutor(t *testing.T, handler http.HandlerFunc, upload providers.TransitUploader) *imaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewImaExecutor(upload)
	executor.client, executor.baseURL, executor.cosHost = server.Client(), server.URL, server.URL
	return executor
}

func imaWriteEnvelope(w http.ResponseWriter, data any) {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "msg": "ok", "data": data})
}

func TestImaActions(t *testing.T) {
	t.Parallel()
	seen := map[string]map[string]any{}
	uploadedCOS := ""
	var uploadCalls int
	upload := func(ctx context.Context, token *models.RuntimeToken, name string, body []byte, mimeType string) (*models.FileRecord, error) {
		uploadCalls++
		return &models.FileRecord{ID: 77, Filename: name, Size: int64(len(body))}, nil
	}
	executor := newImaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/source/report.md" {
			_, _ = w.Write([]byte("# Source"))
			return
		}
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/cos/") {
			uploadedCOS = r.URL.Path
			_, _ = w.Write([]byte(""))
			return
		}
		if r.Header.Get("ima-openapi-clientid") != "test-client" || r.Header.Get("ima-openapi-apikey") != "test-api-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		seen[r.URL.Path] = body
		switch r.URL.Path {
		case "/openapi/note/v1/search_note":
			imaWriteEnvelope(w, map[string]any{"search_note_infos": []any{
				map[string]any{"note_book_info": map[string]any{"note_id": "n1", "title": "Note"}, "highlightInfo": map[string]any{"title": "Note"}},
			}, "is_end": true, "total_hit_num": 1})
		case "/openapi/note/v1/list_notebook":
			imaWriteEnvelope(w, map[string]any{"note_folder_infos": []any{map[string]any{"folder_id": "f1", "name": "Work", "note_number": 3}}, "is_end": true})
		case "/openapi/note/v1/list_note":
			imaWriteEnvelope(w, map[string]any{"note_book_list": []any{map[string]any{"note_id": "n1", "title": "Note"}}, "is_end": true})
		case "/openapi/note/v1/get_doc_content":
			imaWriteEnvelope(w, map[string]any{"content": "hello note"})
		case "/openapi/note/v1/import_doc", "/openapi/note/v1/append_doc":
			imaWriteEnvelope(w, map[string]any{"note_id": "n1"})
		case "/openapi/wiki/v1/search_knowledge_base", "/openapi/wiki/v1/get_addable_knowledge_base_list":
			imaWriteEnvelope(w, map[string]any{"info_list": []any{map[string]any{"id": "kb1", "name": "Docs"}},
				"addable_knowledge_base_list": []any{map[string]any{"id": "kb1", "name": "Docs"}}, "is_end": true})
		case "/openapi/wiki/v1/get_knowledge_base":
			imaWriteEnvelope(w, map[string]any{"infos": map[string]any{"kb1": map[string]any{"name": "Docs"}}})
		case "/openapi/wiki/v1/get_knowledge_list":
			imaWriteEnvelope(w, map[string]any{
				"knowledge_list": []any{
					map[string]any{"media_id": "m1", "title": "Doc"},
					map[string]any{"folder_id": "fd1", "name": "Folder"},
				},
				"current_path": []any{map[string]any{"folder_id": "fd1", "name": "Folder"}}, "is_end": true,
			})
		case "/openapi/wiki/v1/search_knowledge":
			imaWriteEnvelope(w, map[string]any{"info_list": []any{map[string]any{"media_id": "m1", "title": "Doc"}}, "is_end": true})
		case "/openapi/wiki/v1/import_urls":
			imaWriteEnvelope(w, map[string]any{"results": map[string]any{"https://example.com": map[string]any{"ret_code": 0, "media_id": "m1"}}})
		case "/openapi/wiki/v1/add_knowledge":
			imaWriteEnvelope(w, map[string]any{"media_id": "m2"})
		case "/openapi/wiki/v1/check_repeated_names":
			imaWriteEnvelope(w, map[string]any{"results": []any{map[string]any{"name": "report.md", "is_repeated": false}}})
		case "/openapi/wiki/v1/create_media":
			imaWriteEnvelope(w, map[string]any{"media_id": "m2", "cos_credential": map[string]any{
				"token": "cos-token", "secret_id": "cos-id", "secret_key": "cos-secret-key",
				"start_time": 1000, "expired_time": 2000, "bucket_name": "bucket", "region": "ap-test", "cos_key": "cos/upload.md",
			}})
		case "/openapi/wiki/v1/get_media_info":
			imaWriteEnvelope(w, map[string]any{"media_type": 7, "url_info": map[string]any{
				"url": serverURL(w, r) + "/source/report.md", "headers": map[string]string{"x-test": "1"},
			}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}, upload)

	cases := []struct {
		action string
		input  map[string]any
		check  func(t *testing.T, result any)
	}{
		{action: "ima.search_notes", input: map[string]any{"query": "Note", "searchType": "content"}, check: func(t *testing.T, result any) {
			record := result.(map[string]any)
			notes := record["notes"].([]map[string]any)
			if len(notes) != 1 || notes[0]["noteId"] != "n1" || record["totalHitCount"] != 1 {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.list_notebooks", input: map[string]any{}, check: func(t *testing.T, result any) {
			notebooks := result.(map[string]any)["notebooks"].([]map[string]any)
			if len(notebooks) != 1 || notebooks[0]["folderId"] != "f1" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.list_notes", input: map[string]any{}, check: func(t *testing.T, result any) {
			notes := result.(map[string]any)["notes"].([]map[string]any)
			if len(notes) != 1 || notes[0]["noteId"] != "n1" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.get_note_content", input: map[string]any{"noteId": "n1"}, check: func(t *testing.T, result any) {
			if result.(map[string]any)["content"] != "hello note" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.create_note", input: map[string]any{"content": "# Hi"}, check: func(t *testing.T, result any) {
			if result.(map[string]any)["noteId"] != "n1" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.append_note", input: map[string]any{"noteId": "n1", "content": "more"}, check: func(t *testing.T, result any) {
			if result.(map[string]any)["noteId"] != "n1" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.search_knowledge_bases", input: map[string]any{"query": ""}, check: func(t *testing.T, result any) {
			bases := result.(map[string]any)["knowledgeBases"].([]map[string]any)
			if len(bases) != 1 || bases[0]["id"] != "kb1" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.get_knowledge_bases", input: map[string]any{"knowledgeBaseIds": []any{"kb1"}}, check: func(t *testing.T, result any) {
			bases := result.(map[string]any)["knowledgeBases"].([]map[string]any)
			if len(bases) != 1 || bases[0]["name"] != "Docs" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.list_addable_knowledge_bases", input: map[string]any{}, check: func(t *testing.T, result any) {
			bases := result.(map[string]any)["knowledgeBases"].([]map[string]any)
			if len(bases) != 1 {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.list_knowledge_items", input: map[string]any{"knowledgeBaseId": "kb1"}, check: func(t *testing.T, result any) {
			record := result.(map[string]any)
			items := record["items"].([]map[string]any)
			if len(items) != 2 || items[0]["itemType"] != "knowledge" || items[1]["itemType"] != "folder" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.search_knowledge_items", input: map[string]any{"knowledgeBaseId": "kb1", "query": "Doc"}, check: func(t *testing.T, result any) {
			items := result.(map[string]any)["items"].([]map[string]any)
			if len(items) != 1 || items[0]["mediaId"] != "m1" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.import_urls", input: map[string]any{"knowledgeBaseId": "kb1", "urls": []any{"https://example.com"}}, check: func(t *testing.T, result any) {
			results := result.(map[string]any)["results"].([]map[string]any)
			if len(results) != 1 || results[0]["mediaId"] != "m1" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.add_note_to_knowledge_base", input: map[string]any{"knowledgeBaseId": "kb1", "noteId": "n1", "title": "Note"}, check: func(t *testing.T, result any) {
			if result.(map[string]any)["mediaId"] != "m2" {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.check_repeated_names", input: map[string]any{"knowledgeBaseId": "kb1", "files": []any{map[string]any{"name": "report.md", "mediaType": 7}}}, check: func(t *testing.T, result any) {
			results := result.(map[string]any)["results"].([]map[string]any)
			if len(results) != 1 || results[0]["isRepeated"] != false {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.upload_file_to_knowledge_base", input: map[string]any{
			"knowledgeBaseId": "kb1", "fileName": "report.md", "fileUrl": executor.baseURL + "/source/report.md",
		}, check: func(t *testing.T, result any) {
			record := result.(map[string]any)
			if record["mediaId"] != "m2" || record["mediaType"] != 7 || record["fileSize"] != 8 || record["duplicate"] != false {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.get_media_info", input: map[string]any{"mediaId": "m1"}, check: func(t *testing.T, result any) {
			record := result.(map[string]any)
			if record["accessible"] != true || record["mediaType"] != 7 {
				t.Fatalf("result = %#v", result)
			}
		}},
		{action: "ima.get_knowledge_item_original", input: map[string]any{"mediaId": "m1"}, check: func(t *testing.T, result any) {
			record := result.(map[string]any)
			file, ok := record["file"].(map[string]any)
			if !ok || file["fileId"] != "77" {
				t.Fatalf("result = %#v", result)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: imaTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			tc.check(t, result)
		})
	}
	if uploadedCOS != "/cos/upload.md" || uploadCalls != 1 {
		t.Fatalf("COS upload = %q calls=%d", uploadedCOS, uploadCalls)
	}
	if seen["/openapi/note/v1/search_note"]["search_type"] != float64(1) {
		t.Fatalf("search_note payload = %#v", seen["/openapi/note/v1/search_note"])
	}
}

func TestImaValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newImaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		imaWriteEnvelope(w, map[string]any{"note_folder_infos": []any{}})
	}, nil)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.list_notebooks", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.list_notebooks", Credentials: `{"clientId":"a"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.unknown", Credentials: imaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.get_knowledge_bases", Credentials: imaTestCredentials, Input: map[string]any{"knowledgeBaseIds": []any{"a", "a"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.search_notes", Credentials: imaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.upload_file_to_knowledge_base", Credentials: imaTestCredentials, Input: map[string]any{
		"knowledgeBaseId": "kb1", "fileName": "report.md", "fileUrl": "javascript:alert(1)",
	}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	credErr := newImaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"code":20004,"msg":"test-api-key invalid"}`)
	}, nil)
	_, err = credErr.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.list_notebooks", Credentials: imaTestCredentials})
	if err == nil || strings.Contains(err.Error(), "test-api-key") {
		t.Fatalf("error leaked secret: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	limited := newImaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"code":20002,"msg":"rate limited"}`)
	}, nil)
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.list_notebooks", Credentials: imaTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	invalid := newImaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "not json")
	}, nil)
	_, err = invalid.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ima.list_notebooks", Credentials: imaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
