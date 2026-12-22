package workspace

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/auth"

	"app/models"
)

func TestAccessResolverMemoizesErrors(t *testing.T) {
	user := &models.User{}
	resolver := NewAccessResolver(auth.WithUser(context.Background(), user))
	boom := errors.New("boom")
	calls := 0
	resolver.load = func(context.Context, *models.User, int64) (*WorkspaceAccess, bool, error) {
		calls++
		return nil, false, boom
	}

	for i := 0; i < 2; i++ {
		if _, _, err := resolver.Access(1); !errors.Is(err, boom) {
			t.Fatalf("call %d err = %v, want boom", i, err)
		}
	}
	if calls != 1 {
		t.Fatalf("loader calls = %d, want 1", calls)
	}
}

func TestAccessResolverKeepsWorkspacesSeparate(t *testing.T) {
	user := &models.User{}
	resolver := NewAccessResolver(auth.WithUser(context.Background(), user))
	access := func(id int64) *WorkspaceAccess {
		return &WorkspaceAccess{Workspace: &models.Workspace{ID: id}}
	}
	calls := map[int64]int{}
	resolver.load = func(_ context.Context, _ *models.User, workspaceID int64) (*WorkspaceAccess, bool, error) {
		calls[workspaceID]++
		return access(workspaceID), true, nil
	}

	a, _, _ := resolver.Access(10)
	b, _, _ := resolver.Access(20)
	if a.Workspace.ID != 10 || b.Workspace.ID != 20 {
		t.Fatalf("access = %d and %d, want 10 and 20", a.Workspace.ID, b.Workspace.ID)
	}

	resolver.Access(10)
	resolver.Access(20)
	if calls[10] != 1 || calls[20] != 1 {
		t.Fatalf("loader calls = %v, want one per workspace", calls)
	}
}
