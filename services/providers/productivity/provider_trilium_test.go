package productivity

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newTriliumTestExecutor(t *testing.T, handler http.HandlerFunc) (*triliumExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTriliumExecutor()
	executor.client = server.Client()
	return executor, server.URL
}

func TestTriliumActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		array    bool
		deleted  bool
	}{
		{"search_notes", map[string]any{"search": "todo"}, http.MethodGet, "/etapi/notes", true, false},
		{"create_note", map[string]any{"parentNoteId": "root", "title": "New"}, http.MethodPost, "/etapi/create-note", false, false},
		{"get_note", map[string]any{"noteId": "n1"}, http.MethodGet, "/etapi/notes/n1", false, false},
		{"update_note", map[string]any{"noteId": "n1", "title": "Updated"}, http.MethodPatch, "/etapi/notes/n1", false, false},
		{"delete_note", map[string]any{"noteId": "n1"}, http.MethodDelete, "/etapi/notes/n1", false, true},
		{"update_note_content", map[string]any{"noteId": "n1", "content": "hello"}, http.MethodPut, "/etapi/notes/n1/content", false, false},
		{"create_branch", map[string]any{"noteId": "n1", "parentNoteId": "root"}, http.MethodPost, "/etapi/branches", false, false},
		{"get_branch", map[string]any{"branchId": "b1"}, http.MethodGet, "/etapi/branches/b1", false, false},
		{"update_branch", map[string]any{"branchId": "b1", "prefix": "p"}, http.MethodPatch, "/etapi/branches/b1", false, false},
		{"delete_branch", map[string]any{"branchId": "b1"}, http.MethodDelete, "/etapi/branches/b1", false, true},
		{"create_attribute", map[string]any{"noteId": "n1", "type": "label", "name": "tag"}, http.MethodPost, "/etapi/attributes", false, false},
		{"get_attribute", map[string]any{"attributeId": "a1"}, http.MethodGet, "/etapi/attributes/a1", false, false},
		{"update_attribute", map[string]any{"attributeId": "a1", "value": "v"}, http.MethodPatch, "/etapi/attributes/a1", false, false},
		{"delete_attribute", map[string]any{"attributeId": "a1"}, http.MethodDelete, "/etapi/attributes/a1", false, true},
		{"list_note_attachments", map[string]any{"noteId": "n1"}, http.MethodGet, "/etapi/notes/n1/attachments", true, false},
		{"get_attachment", map[string]any{"attachmentId": "att1"}, http.MethodGet, "/etapi/attachments/att1", false, false},
		{"update_attachment", map[string]any{"attachmentId": "att1", "title": "t"}, http.MethodPatch, "/etapi/attachments/att1", false, false},
		{"delete_attachment", map[string]any{"attachmentId": "att1"}, http.MethodDelete, "/etapi/attachments/att1", false, true},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor, baseURL := newTriliumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer trilium-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "search_notes" && r.URL.Query().Get("search") != "todo" {
					t.Errorf("search = %q", r.URL.Query().Get("search"))
				}
				if tc.deleted {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if tc.array {
					if tc.action == "list_note_attachments" {
						_, _ = w.Write([]byte(`[{"attachmentId":"att1"}]`))
					} else {
						_, _ = w.Write([]byte(`{"results":[{"noteId":"n1"}]}`))
					}
					return
				}
				_, _ = w.Write([]byte(`{"note":{"noteId":"n1"},"branch":{"branchId":"b1"},"attribute":{"attributeId":"a1"},"attachment":{"attachmentId":"att1"}}`))
			})
			creds := fmt.Sprintf(`{"apiKey":"trilium-secret","baseUrl":%q}`, baseURL)
			out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
				ActionID: "trilium." + tc.action, Credentials: creds, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if tc.deleted && record["deleted"] != true {
				t.Fatalf("output = %v", record)
			}
		})
	}
}

func TestTriliumContentAndAttachments(t *testing.T) {
	t.Parallel()

	executor, baseURL := newTriliumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer trilium-secret" {
			t.Errorf("authorization = %q", got)
		}
		switch {
		case r.URL.Path == "/etapi/notes/n1/content" && r.Method == http.MethodGet:
			w.Header().Set("content-type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("hello world"))
		case r.URL.Path == "/etapi/attachments" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"attachmentId":"att1"}`))
		case r.URL.Path == "/etapi/attachments/att1/content" && r.Method == http.MethodPut:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/etapi/attachments/att1" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"attachmentId":"att1","title":"file.txt"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	creds := fmt.Sprintf(`{"apiKey":"trilium-secret","baseUrl":%q}`, baseURL)

	out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "trilium.get_note_content", Credentials: creds, Input: map[string]any{"noteId": "n1"},
	})
	if err != nil || out.(map[string]any)["content"] != "hello world" {
		t.Fatalf("get_note_content = %v, %v", out, err)
	}

	uploadExecutor, uploadBaseURL := newTriliumTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/etapi/attachments" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"attachmentId":"att1"}`))
		case r.URL.Path == "/etapi/attachments/att1/content" && r.Method == http.MethodPut:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/etapi/attachments/att1" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"attachmentId":"att1"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	sourceServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("file content"))
	})
	uploaded, err := uploadExecutor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "trilium.upload_attachment",
		Credentials: fmt.Sprintf(`{"apiKey":"trilium-secret","baseUrl":%q}`, uploadBaseURL),
		Input:       map[string]any{"ownerId": "n1", "fileUrl": sourceServer.URL + "/file.txt", "role": "file"},
	})
	if err != nil || uploaded.(map[string]any)["attachment"] == nil {
		t.Fatalf("upload_attachment = %v, %v", uploaded, err)
	}
}

func TestTriliumValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor, baseURL := newTriliumTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"trilium-secret rejected"}`))
	})
	creds := fmt.Sprintf(`{"apiKey":"trilium-secret","baseUrl":%q}`, baseURL)

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: "trilium.get_note", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: "trilium.get_note", Credentials: `{"apiKey":"trilium-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: "trilium.get_note", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: "trilium.update_note", Credentials: creds, Input: map[string]any{"noteId": "n1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: "trilium.get_note", Credentials: creds, Input: map[string]any{"noteId": "n1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "trilium-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: "trilium.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
