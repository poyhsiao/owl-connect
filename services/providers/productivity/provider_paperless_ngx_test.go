package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const paperlessTestCredentials = `{"apiKey":"paperless-secret","baseUrl":"https://paperless.example.com"}`

func newPaperlessTestExecutor(t *testing.T, handler http.HandlerFunc) (*paperlessExecutor, string) {
	t.Helper()
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPaperlessExecutor(nil, nil)
	executor.client = server.Client()
	credential, _ := json.Marshal(map[string]any{"apiKey": "paperless-secret", "baseUrl": server.URL})
	return executor, string(credential)
}

func paperlessTestCredentialsWithServer(credentials string, serverURL string) string {
	var payload map[string]any
	_ = json.Unmarshal([]byte(credentials), &payload)
	payload["baseUrl"] = serverURL
	encoded, _ := json.Marshal(payload)

	return string(encoded)
}

func TestPaperlessAllCatalogActionsExecutable(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	raw, err := os.ReadFile("../../catalog/paperless_ngx.json")
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			ID          string         `json:"id"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/next_asn/"):
			_, _ = w.Write([]byte(`42`))
		case strings.HasSuffix(r.URL.Path, "/deactivate_totp/"):
			_, _ = w.Write([]byte(`true`))
		case strings.HasSuffix(r.URL.Path, "/chat/"):
			_, _ = w.Write([]byte(`answer text`))
		case strings.Contains(r.URL.Path, "/notes/") || strings.HasSuffix(r.URL.Path, "/autocomplete/") ||
			strings.HasSuffix(r.URL.Path, "/history/") || strings.HasSuffix(r.URL.Path, "/summary/") ||
			strings.HasSuffix(r.URL.Path, "/active/") ||
			(strings.Contains(r.URL.Path, "/documents/") && strings.HasSuffix(r.URL.Path, "/share_links/")):
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/":
			_, _ = w.Write([]byte(`{"results":[{"id":1,"task_id":"T1"}],"count":1}`))
		case strings.Contains(r.URL.Path, "/logs/"):
			_, _ = w.Write([]byte(`["line1"]`))
		case strings.HasSuffix(r.URL.Path, "/config/"):
			_, _ = w.Write([]byte(`[{"id":1,"name":"app"}]`))
		case strings.HasSuffix(r.URL.Path, "/download/") || strings.HasSuffix(r.URL.Path, "/thumb/") || strings.HasSuffix(r.URL.Path, "/bulk_download/"):
			_, _ = w.Write([]byte(`pdf-bytes`))
		default:
			_, _ = w.Write([]byte(`{"results":[],"count":0,"next":null,"previous":null,"success":true,"id":1,"root_id":1,"task_id":"T1","result":1,"slug":"s","lines":[],"terms":[],"logs":[]}`))
		}
	})
	upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 9, Filename: filename, Size: int64(len(body)), Mime: &mimeType}, nil
	}
	readTransit := func(_ context.Context, _ *models.RuntimeToken, _ int64) (*models.FileRecord, []byte, error) {
		mime := "application/pdf"
		return &models.FileRecord{Filename: "doc.pdf", Mime: &mime}, []byte("pdf-bytes"), nil
	}
	executor := NewPaperlessExecutor(upload, readTransit)
	executor.client = server.Client()
	credentials := paperlessTestCredentialsWithServer(paperlessTestCredentials, server.URL)

	overrides := map[string]map[string]any{
		"acknowledge_tasks":             {"all": true},
		"update_document":               {"id": 1, "title": "Updated"},
		"update_user":                   {"id": 1, "username": "updated"},
		"update_workflow_action":        {"id": 1, "type": "assign_tags"},
		"update_workflow_trigger":       {"id": 1, "type": "schedule"},
		"get_task":                      {"task_id": "T1"},
		"get_task_status_counts":        {"task_id": "T1"},
		"add_document_note":             {"id": 1, "note": "hello"},
		"delete_document_note":          {"id": 1, "note_id": 2},
		"delete_document_version":       {"id": 1, "version_id": 2},
		"update_document_version_label": {"id": 1, "version_id": 2, "version_label": "v2"},
		"bulk_delete_processed_mail":    {"mail_ids": []any{1, 2}},
		"bulk_edit_documents":           {"documents": []any{1, 2}, "method": "modify"},
		"bulk_edit_objects":             {"object_type": "documents", "operation": "set_permissions", "objects": []any{1}, "owner": 1},
		"bulk_download_documents":       {"documents": []any{1, 2}},
		"create_workflow":               {"name": "flow", "triggers": []any{}, "actions": []any{}},
		"delete_documents":              {"documents": []any{1, 2}},
		"delete_document":               {"id": 1},
		"edit_document_pdf":             {"documents": []any{1, 2}, "operations": []any{"1"}},
		"email_document":                {"id": 1, "addresses": []any{"a@example.com"}, "subject": "s", "message": "m"},
		"email_documents":               {"documents": []any{1, 2}, "addresses": []any{"a@example.com"}, "subject": "s", "message": "m"},
		"get_document_history":          {"id": 1},
		"get_document_root":             {"id": 1},
		"get_document_suggestions":      {"id": 1},
		"get_document_ai_suggestions":   {"id": 1},
		"get_document_thumbnail":        {"id": 1},
		"get_selection_data":            {"documents": []any{1, 2}},
		"list_document_notes":           {"id": 1},
		"list_document_share_links":     {"id": 1},
		"merge_documents":               {"documents": []any{1, 2}},
		"merge_documents_as_versions":   {"documents": []any{1, 2}, "root_document_id": 1},
		"process_mail_account":          {"id": 1},
		"rebuild_share_link_bundle":     {"id": 1},
		"remove_document_password":      {"documents": []any{1, 2}, "password": "pw"},
		"reprocess_documents":           {"documents": []any{1, 2}},
		"restore_trash_documents":       {"documents": []any{1, 2}},
		"rotate_documents":              {"documents": []any{1, 2}, "degrees": 90},
		"run_task":                      {"task_type": "index"},
		"get_log":                       {"name": "paperless.log"},
		"update_document_version":       {"id": 1, "file": map[string]any{"fileId": "1"}},
		"upload_document":               {"file": map[string]any{"fileId": "1"}},
		"create_share_link":             {"document": 1},
		"create_share_link_bundle":      {"document_ids": []any{1, 2}},
		"deactivate_user_totp":          {"id": 1},
		"delete_group":                  {"id": 1},
		"delete_user":                   {"id": 1},
		"delete_workflow":               {"id": 1},
		"delete_workflow_trigger":       {"id": 1},
		"delete_workflow_action":        {"id": 1},
		"get_workflow":                  {"id": 1},
		"get_workflow_trigger":          {"id": 1},
		"get_workflow_action":           {"id": 1},
		"update_profile":                {"email": "a@example.com"},
		"update_ui_settings":            {"settings": map[string]any{"a": 1}},
		"test_storage_path":             {"path": "/docs", "document": 1},
	}

	shortOverrides := make(map[string]map[string]any, len(overrides))
	for key, value := range overrides {
		shortOverrides[strings.TrimPrefix(key, "paperless_ngx.")] = value
	}

	for _, action := range catalog.Actions {
		t.Run(action.ID, func(t *testing.T) {
			input := map[string]any{}
			properties, _ := action.InputSchema["properties"].(map[string]any)
			required, _ := action.InputSchema["required"].([]any)
			for _, item := range required {
				key, _ := item.(string)
				schema, _ := properties[key].(map[string]any)
				switch schema["type"] {
				case "array":
					input[key] = []any{1, 2}
				case "object":
					input[key] = map[string]any{"a": 1}
				case "boolean":
					input[key] = true
				case "integer", "number":
					input[key] = 1
				default:
					input[key] = "x"
				}
			}
			for key, value := range shortOverrides[strings.TrimPrefix(action.ID, "paperless_ngx.")] {
				input[key] = value
			}
			if _, ok := properties["id"]; ok {
				if _, overridden := input["id"]; !overridden {
					input["id"] = 1
				}
			}
			if _, ok := properties["task_id"]; ok {
				if _, overridden := input["task_id"]; !overridden {
					input["task_id"] = "T1"
				}
			}
			if strings.Contains(action.ID, ".update_") && !strings.Contains(action.ID, ".update_document_config") {
				hasBody := false
				for _, key := range []string{"name", "title", "email", "values", "settings", "version_label", "permissions", "username", "path", "note"} {
					if _, ok := input[key]; ok {
						hasBody = true
					}
				}
				if !hasBody {
					input["name"] = "updated"
				}
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action.ID, Credentials: credentials, Token: &models.RuntimeToken{}, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute %s: %v (input %v)", action.ID, err, input)
			}
		})
	}
	if len(catalog.Actions) != 139 {
		t.Fatalf("catalog has %d actions, want 139", len(catalog.Actions))
	}
}

func TestPaperlessRequests(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
	}{
		{action: "paperless_ngx.get_document", input: map[string]any{"id": 7, "full_perms": true}, wantPath: "/api/documents/7/", wantQuery: "full_perms=true"},
		{action: "paperless_ngx.update_document", input: map[string]any{"id": 7, "title": "New"}, wantMethod: http.MethodPatch, wantPath: "/api/documents/7/", wantBody: map[string]any{"title": "New"}},
		{action: "paperless_ngx.delete_document", input: map[string]any{"id": 7}, wantMethod: http.MethodDelete, wantPath: "/api/documents/7/"},
		{action: "paperless_ngx.list_documents", input: map[string]any{"query": "hello", "page": 2}, wantPath: "/api/documents/", wantQuery: "page=2&query=hello"},
		{action: "paperless_ngx.create_tag", input: map[string]any{"name": "Urgent", "color": "red"}, wantMethod: http.MethodPost, wantPath: "/api/tags/", wantBody: map[string]any{"name": "Urgent"}},
		{action: "paperless_ngx.list_tasks", input: map[string]any{"status": "FAILURE"}, wantPath: "/api/tasks/", wantQuery: "status=FAILURE"},
		{action: "paperless_ngx.global_search", input: map[string]any{"query": "invoice", "db_only": true}, wantPath: "/api/search/", wantQuery: "db_only=true&query=invoice"},
		{action: "paperless_ngx.get_log", input: map[string]any{"name": "mail.log", "limit": 10}, wantPath: "/api/logs/mail.log/", wantQuery: "limit=10"},
		{action: "paperless_ngx.list_share_links", input: map[string]any{"page_size": 5}, wantPath: "/api/share_links/", wantQuery: "page_size=5"},
		{action: "paperless_ngx.delete_tag", input: map[string]any{"id": 3}, wantMethod: http.MethodDelete, wantPath: "/api/tags/3/"},
		{action: "paperless_ngx.email_document", input: map[string]any{"id": 4, "addresses": []any{"a@example.com", "b@example.com"}, "subject": "Doc", "message": "See attached"}, wantMethod: http.MethodPost, wantPath: "/api/documents/email/", wantBody: map[string]any{"addresses": "a@example.com,b@example.com", "subject": "Doc"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Token paperless-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				if strings.HasSuffix(tc.wantPath, "/logs/mail.log/") {
					_, _ = w.Write([]byte(`["line1"]`))
					return
				}
				_, _ = w.Write([]byte(`{"results":[{"id":1,"slug":"abc"}],"count":1,"next":null,"previous":null}`))
			})
			executor := NewPaperlessExecutor(nil, nil)
			executor.client = server.Client()
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: paperlessTestCredentialsWithServer(paperlessTestCredentials, server.URL), Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestPaperlessFileTransfers(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/download/"):
			_, _ = w.Write([]byte("pdf-bytes"))
		case r.Method == http.MethodPost && r.URL.Path == "/api/documents/post_document/":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("ParseMultipartForm: %v", err)
			}
			_, header, err := r.FormFile("document")
			if err != nil {
				t.Errorf("FormFile: %v", err)
			} else if header.Filename != "doc.pdf" {
				t.Errorf("filename = %q", header.Filename)
			}
			if r.FormValue("title") != "Invoice" {
				t.Errorf("title = %q", r.FormValue("title"))
			}
			_, _ = w.Write([]byte(`"task-1"`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		if string(body) != "pdf-bytes" || filename != "document-1.pdf" {
			t.Errorf("upload = %q %q", filename, body)
		}
		return &models.FileRecord{ID: 5, Filename: filename, Size: int64(len(body))}, nil
	}
	readTransit := func(_ context.Context, _ *models.RuntimeToken, id int64) (*models.FileRecord, []byte, error) {
		if id != 3 {
			t.Errorf("fileId = %d", id)
		}
		return &models.FileRecord{Filename: "doc.pdf"}, []byte("pdf-bytes"), nil
	}
	executor := NewPaperlessExecutor(upload, readTransit)
	executor.client = server.Client()
	credentials := paperlessTestCredentialsWithServer(paperlessTestCredentials, server.URL)

	downloaded, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "paperless_ngx.download_document", Credentials: credentials,
		Token: &models.RuntimeToken{}, Input: map[string]any{"id": 1},
	})
	if err != nil {
		t.Fatalf("download_document: %v", err)
	}
	if downloaded.(map[string]any)["fileId"] != "5" {
		t.Fatalf("download output = %v", downloaded)
	}

	uploaded, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "paperless_ngx.upload_document", Credentials: credentials,
		Token: &models.RuntimeToken{},
		Input: map[string]any{"file": map[string]any{"fileId": "3"}, "title": "Invoice"},
	})
	if err != nil {
		t.Fatalf("upload_document: %v", err)
	}
	if uploaded.(map[string]any)["task_id"] != "task-1" {
		t.Fatalf("upload output = %v", uploaded)
	}
}

func TestPaperlessValidationAndErrors(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	executor, credentials := newPaperlessTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"paperless-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperless_ngx.get_profile", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperless_ngx.get_document", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "paperless_ngx.acknowledge_tasks", Credentials: credentials,
		Input: map[string]any{"all": true, "tasks": []any{1}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "paperless_ngx.merge_documents_as_versions", Credentials: credentials,
		Input: map[string]any{"documents": []any{1, 2}, "root_document_id": 3},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperless_ngx.get_profile", Credentials: credentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "paperless-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperless_ngx.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited, limitedCreds := newPaperlessTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "paperless_ngx.get_profile", Credentials: limitedCreds})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
