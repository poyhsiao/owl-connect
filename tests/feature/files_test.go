package feature_test

import (
	"context"
	"encoding/base64"
	"io/fs"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/files"
	"app/services/runtime"
	"app/tests"
)

type memoryStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	mimes   map[string]string
}

func newMemoryStore() *memoryStore {
	return &memoryStore{objects: map[string][]byte{}, mimes: map[string]string{}}
}

func (s *memoryStore) Put(_ context.Context, key string, body []byte, mime string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = append([]byte(nil), body...)
	s.mimes[key] = mime
	return nil
}

func (s *memoryStore) Get(_ context.Context, key string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.objects[key]
	if !ok {
		return nil, "", fs.ErrNotExist
	}
	return append([]byte(nil), body...), s.mimes[key], nil
}

func (s *memoryStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	delete(s.mimes, key)
	return nil
}

func (s *memoryStore) has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.objects[key]
	return ok
}

func fileClient(t *testing.T, store *memoryStore) *laraveltest.Client {
	t.Helper()
	client := tests.New(t)
	services.From(client.Context()).Files = files.NewFileService(store)
	return client
}

func fileToken(t *testing.T, client *laraveltest.Client, workspaceID int64) string {
	t.Helper()
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), workspaceID, runtime.IssueRuntimeTokenInput{Name: "files"})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return plain
}

func uploadJSON(client *laraveltest.Client, token, filename, content string) *webtest.Response {
	return client.WithToken(token).PostJSON("/v1/files", map[string]any{
		"filename":      filename,
		"contentBase64": base64.StdEncoding.EncodeToString([]byte(content)),
		"mime":          "text/plain",
	})
}

func fileIDFor(t *testing.T, client *laraveltest.Client, workspaceID int64, filename string) int64 {
	t.Helper()
	record, err := model.Query[models.FileRecord]().Scope(models.FileForWorkspace(workspaceID)).WhereEq("filename", filename).First(client.Context())
	if err != nil {
		t.Fatalf("find uploaded file: %v", err)
	}
	return record.ID
}

// BDD triggers-files-mcp.feature scenario 4: file content is stored in the
// S3-compatible store under the Workspace prefix and is unreadable from
// another Workspace (see TestFileSameNameIsolatedAcrossWorkspaces).
func TestFileUploadStoresUnderWorkspacePrefix(t *testing.T) {
	store := newMemoryStore()
	client := fileClient(t, store)
	ws := client.Create(factories.Workspace)
	token := fileToken(t, client, ws.ID)

	resp := uploadJSON(client, token, "note.txt", "hello from workspace A")
	resp.AssertStatus(201)

	id := fileIDFor(t, client, ws.ID, "note.txt")
	record, err := model.Query[models.FileRecord]().WhereEq("id", id).First(client.Context())
	if err != nil {
		t.Fatalf("read file record: %v", err)
	}
	prefix := "workspaces/" + strconv.FormatInt(ws.ID, 10) + "/"
	if !strings.HasPrefix(record.Path, prefix) {
		t.Fatalf("path %q is outside workspace prefix %q", record.Path, prefix)
	}
	if !store.has(record.Path) || string(mustGet(t, store, record.Path)) != "hello from workspace A" {
		t.Fatalf("content was not stored under %q", record.Path)
	}
}

func TestFileSameNameIsolatedAcrossWorkspaces(t *testing.T) {
	store := newMemoryStore()
	client := fileClient(t, store)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	tokenA := fileToken(t, client, wsA.ID)
	tokenB := fileToken(t, client, wsB.ID)

	uploadJSON(client, tokenA, "report.txt", "A content").AssertStatus(201)
	uploadJSON(client, tokenB, "report.txt", "B content").AssertStatus(201)

	recordA, err := model.Query[models.FileRecord]().Scope(models.FileForWorkspace(wsA.ID)).WhereEq("filename", "report.txt").First(client.Context())
	if err != nil {
		t.Fatalf("find A file: %v", err)
	}
	recordB, err := model.Query[models.FileRecord]().Scope(models.FileForWorkspace(wsB.ID)).WhereEq("filename", "report.txt").First(client.Context())
	if err != nil {
		t.Fatalf("find B file: %v", err)
	}
	if recordA.ID == recordB.ID || recordA.Path == recordB.Path {
		t.Fatalf("workspaces share a file: A=%+v B=%+v", recordA, recordB)
	}
	if !strings.HasPrefix(recordA.Path, "workspaces/"+strconv.FormatInt(wsA.ID, 10)+"/") ||
		!strings.HasPrefix(recordB.Path, "workspaces/"+strconv.FormatInt(wsB.ID, 10)+"/") {
		t.Fatalf("unexpected prefixes: A=%q B=%q", recordA.Path, recordB.Path)
	}
	if string(mustGet(t, store, recordA.Path)) != "A content" || string(mustGet(t, store, recordB.Path)) != "B content" {
		t.Fatal("workspace contents were mixed")
	}

	client.WithToken(tokenA).Get("/v1/files/" + strconv.FormatInt(recordB.ID, 10)).AssertStatus(404)
}

func TestFileCrossWorkspaceDownloadDeleteAndMultipart(t *testing.T) {
	store := newMemoryStore()
	client := fileClient(t, store)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	tokenA := fileToken(t, client, wsA.ID)
	tokenB := fileToken(t, client, wsB.ID)

	client.WithToken(tokenA).Upload("/v1/files", url.Values{}, webtest.File{
		Field: "file", Name: "multipart.txt", Content: []byte("multipart body"),
	}).AssertStatus(201)
	id := fileIDFor(t, client, wsA.ID, "multipart.txt")
	path := "/v1/files/" + strconv.FormatInt(id, 10)

	otherGet := client.WithToken(tokenB).Get(path)
	otherGet.AssertStatus(404)
	if !strings.Contains(otherGet.Body, "file_not_found") {
		t.Fatalf("cross-workspace error leaked details: %s", otherGet.Body)
	}
	client.WithToken(tokenB).Delete(path).AssertStatus(404)

	ok := client.WithToken(tokenA).Get(path)
	ok.AssertStatus(200)
	if string(ok.Body) != "multipart body" {
		t.Fatalf("unexpected download body %q", ok.Body)
	}
	if !strings.HasPrefix(ok.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("unexpected content type %q", ok.Header.Get("Content-Type"))
	}
	if !strings.Contains(ok.Header.Get("Content-Disposition"), "multipart.txt") {
		t.Fatalf("unexpected content disposition %q", ok.Header.Get("Content-Disposition"))
	}

	client.WithToken(tokenA).Delete(path).AssertStatus(204)
	record, err := model.Query[models.FileRecord]().WhereEq("id", id).First(client.Context())
	if err == nil {
		t.Fatalf("file row %d still exists", record.ID)
	}
	client.WithToken(tokenA).Get(path).AssertStatus(404)
}

func mustGet(t *testing.T, store *memoryStore, key string) []byte {
	t.Helper()
	body, _, err := store.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("read stored object %q: %v", key, err)
	}
	return body
}
