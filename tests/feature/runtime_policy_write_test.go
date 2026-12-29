package feature_test

import (
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func TestRuntimePolicyAndTokenGrantWritesRequireSessionPermission(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	user, ws := provisionActor(t, client)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	policyURL := "/workspaces/" + itoa(ws.ID) + "/policy"
	grantsURL := "/workspaces/" + itoa(ws.ID) + "/tokens/" + itoa(tokenID(t, client, plain)) + "/grants"

	// Runtime tokens cannot edit workspace policy or token grants.
	client.WithToken(plain).PostJSON(policyURL, map[string]any{"blockedActions": []string{"example.*"}}).AssertStatus(401)
	client.WithToken(plain).PostJSON(grantsURL, map[string]any{"allowedActions": []string{"*"}}).AssertStatus(401)

	// Session permission can write policy; invalid rules are rejected.
	client.ActingAs(user).PostJSON(policyURL, map[string]any{"blockedActions": []string{"bad rule"}}).AssertStatus(422)
	client.ActingAs(user).PostJSON(policyURL, map[string]any{"blockedActions": []string{"example.*"}}).AssertStatus(200)
	client.ActingAs(user).PostJSON(policyURL, map[string]any{
		"blockedActions": []string{"example.*"},
		"allowedActions": []string{"googledrive.files.*", "googledrive.files.get"},
	}).AssertStatus(200)

	read := client.WithToken(plain).GetJSON("/api/runtime-policy")
	read.AssertStatus(200)
	if !strings.Contains(read.Body, "example.*") {
		t.Fatalf("runtime-policy = %s, want blockedActions", read.Body)
	}

	// Policy denial before any execution.
	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{}}).AssertStatus(403)

	// Grants can be updated by session, restoring access for this token.
	client.ActingAs(user).PostJSON(policyURL, map[string]any{"blockedActions": []string{}}).AssertStatus(200)
	client.ActingAs(user).PostJSON(grantsURL, map[string]any{"allowedActions": []string{"example.*"}}).AssertStatus(200)
	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{"ok": true}}).AssertStatus(200)

	// Token-level blockedActions can be edited and denies even an allowed action.
	client.ActingAs(user).PostJSON(grantsURL, map[string]any{
		"allowedActions": []string{"example.*"}, "blockedActions": []string{"example.echo"},
	}).AssertStatus(200)
	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{}}).AssertStatus(403)
}

func tokenID(t *testing.T, client *laraveltest.Client, plain string) int64 {
	t.Helper()
	row, err := model.Query[models.RuntimeToken]().WhereEq("token_hash", runtime.HashRuntimeToken(plain)).First(client.Context())
	if err != nil {
		t.Fatalf("find token: %v", err)
	}
	return row.ID
}
