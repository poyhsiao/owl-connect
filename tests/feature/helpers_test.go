package feature_test

// Shared fixtures for the HTTP feature tests. Helpers live here when more than
// one subsystem file uses them; file-local setup stays beside its tests.

import (
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/services/connections"
	"app/services/contract"
	"app/services/workspace"
	"app/tests"
)

func itoa(id int64) string {
	return formatInt(id)
}

func formatInt(id int64) string {
	if id == 0 {
		return "0"
	}
	neg := id < 0
	if neg {
		id = -id
	}
	var digits []byte
	for id > 0 {
		digits = append([]byte{byte('0' + id%10)}, digits...)
		id /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}

func slugOf(name string) string {
	// factories.User names look like "User 12" -> slug "user-12"
	var out []rune
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out = append(out, r)
		case r >= 'A' && r <= 'Z':
			out = append(out, r-'A'+'a')
		default:
			out = append(out, '-')
		}
	}
	// collapse repeated dashes crudely (test helper only)
	s := string(out)
	for len(s) > 0 && s[0] == '-' {
		s = s[1:]
	}
	for len(s) > 0 && s[len(s)-1] == '-' {
		s = s[:len(s)-1]
	}
	return s
}

// connectionLifecycle is the fixture for connection-lifecycle.feature's
// Background: Workspace 甲 with one api_key Connection, an Owner, and a
// Member holding only connections.read.
type connectionLifecycle struct {
	client     *laraveltest.Client
	workspace  models.Workspace
	connection models.Connection
	owner      models.User
	reader     models.User
}

func newConnectionLifecycle(t *testing.T) *connectionLifecycle {
	t.Helper()

	client := tests.New(t)
	client.Seed("database")

	workspace := client.Create(factories.Workspace)
	connection := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = workspace.ID
		c.Provider = "example"
		c.Name = "default"
		c.Revision = 1
	})

	owner := client.Create(factories.User)
	memberWithRole(t, client, workspace.ID, owner.ID, allPermissions(t, client))

	reader := client.Create(factories.User)
	memberWithRole(t, client, workspace.ID, reader.ID, []string{models.PermissionConnectionsRead})

	return &connectionLifecycle{client: client, workspace: workspace, connection: connection, owner: owner, reader: reader}
}

// memberWithRole creates a workspace role granting keys and joins user to it.
func memberWithRole(t *testing.T, client *laraveltest.Client, workspaceID, userID int64, keys []string) {
	t.Helper()

	role := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = workspaceID })
	permissions, err := model.Query[models.Permission]().WhereIn("key", keys).Get(client.Context())
	if err != nil {
		t.Fatalf("permissions: %v", err)
	}
	ids := make([]int64, 0, len(permissions))
	for _, p := range permissions {
		ids = append(ids, p.ID)
	}
	if err := model.AttachTo(client.Context(), &role, "permissions", ids...); err != nil {
		t.Fatalf("attach permissions: %v", err)
	}
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: workspaceID, UserID: userID, RoleID: role.ID}); err != nil {
		t.Fatalf("membership: %v", err)
	}
}

func allPermissions(t *testing.T, client *laraveltest.Client) []string {
	t.Helper()

	permissions, err := model.Query[models.Permission]().Get(client.Context())
	if err != nil {
		t.Fatalf("permissions: %v", err)
	}
	keys := make([]string, 0, len(permissions))
	for _, p := range permissions {
		keys = append(keys, p.Key)
	}

	return keys
}

func storedConnection(t *testing.T, fixture *connectionLifecycle, provider, name string) (models.Connection, error) {
	t.Helper()

	return model.Query[models.Connection]().
		WhereEq("workspace_id", fixture.workspace.ID).
		WhereEq("provider", provider).
		WhereEq("name", name).
		First(fixture.client.Context())
}

func isCredentialInvalid(err error) bool {
	var runtimeError *contract.RuntimeError

	return errors.As(err, &runtimeError) && runtimeError.Code == contract.ErrCredentialInvalid.Code
}

func startProviderRequest(t *testing.T, fixture *connectionLifecycle, service *connections.Service, provider, name, value string) string {
	t.Helper()

	request, err := service.StartRequest(fixture.client.Context(), connections.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    provider,
		Name:        name,
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start request: %v", err)
	}

	return request.State
}

// assertRejectedCreate proves a credential the fake provider rejects creates
// no Connection at all, not merely no update.
func assertRejectedCreate(t *testing.T, fixture *connectionLifecycle, service *connections.Service, provider string) {
	t.Helper()

	state := startProviderRequest(t, fixture, service, provider, "rejected-create", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(fixture.client.Context(), fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected create err = %v, want connection_credential_invalid", err)
	}
	if _, err := storedConnection(t, fixture, provider, "rejected-create"); !db.IsNotFound(err) {
		t.Fatalf("rejected create stored a Connection: %v", err)
	}
}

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

func provisionActor(t *testing.T, client *laraveltest.Client) (*models.User, *models.Workspace) {
	t.Helper()

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	return &user, ws
}
