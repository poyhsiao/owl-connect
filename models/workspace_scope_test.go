package models_test

import (
	"context"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/model"

	"app/models"
)

// compiledSQL compiles a scoped query without executing it. A PostgreSQL
// connection is used only for its dialect: Open is lazy, so nothing dials.
func compiledSQL[T any](t *testing.T, scope func(*model.Builder[T]) *model.Builder[T]) (string, []any) {
	t.Helper()

	conn, err := db.Open(db.Config{URL: "postgres://user:pass@127.0.0.1:1/none"}, postgres.Driver)
	if err != nil {
		t.Fatalf("open dialect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	sql, args, err := model.Query[T]().Scope(scope).ToSQL(conn.Context(context.Background()))
	if err != nil {
		t.Fatalf("compile scope: %v", err)
	}
	return sql, args
}

func assertWorkspaceScope(t *testing.T, sql string, args []any, table string) {
	t.Helper()

	if !strings.Contains(sql, `from "`+table+`"`) {
		t.Errorf("query does not read %s: %s", table, sql)
	}
	if !strings.Contains(sql, `"workspace_id" = $1`) {
		t.Errorf("query does not filter workspace_id: %s", sql)
	}
	if len(args) != 1 || args[0] != int64(7) {
		t.Errorf("args = %v, want [7]", args)
	}
}

func TestForWorkspaceScopes(t *testing.T) {
	t.Run("RuntimePolicy", func(t *testing.T) {
		sql, args := compiledSQL(t, models.RuntimePolicyForWorkspace(7))
		assertWorkspaceScope(t, sql, args, "runtime_policies")
	})

	t.Run("IdempotencyRecord", func(t *testing.T) {
		sql, args := compiledSQL(t, models.IdempotencyRecordForWorkspace(7))
		assertWorkspaceScope(t, sql, args, "idempotency_records")
	})

	t.Run("OAuthApp", func(t *testing.T) {
		sql, args := compiledSQL(t, models.OAuthAppForWorkspace(7))
		assertWorkspaceScope(t, sql, args, "oauth_apps")
	})

	t.Run("WorkspaceMember", func(t *testing.T) {
		sql, args := compiledSQL(t, models.WorkspaceMemberForWorkspace(7))
		assertWorkspaceScope(t, sql, args, "workspace_members")
	})

	t.Run("ProviderPreference", func(t *testing.T) {
		sql, args := compiledSQL(t, models.ProviderPreferenceForWorkspace(7))
		assertWorkspaceScope(t, sql, args, "provider_preferences")
	})

	t.Run("Permission", func(t *testing.T) {
		sql, args := compiledSQL(t, models.PermissionForWorkspace(7))

		if !strings.Contains(sql, `from "permissions"`) {
			t.Errorf("query does not read permissions: %s", sql)
		}
		if !strings.Contains(sql, `"role_permission"."permission_id"`) {
			t.Errorf("query does not scope through role_permission: %s", sql)
		}
		if !strings.Contains(sql, `"roles"."workspace_id" = $1`) {
			t.Errorf("query does not filter the role's workspace_id: %s", sql)
		}
		if len(args) != 1 || args[0] != int64(7) {
			t.Errorf("args = %v, want [7]", args)
		}
	})
}
