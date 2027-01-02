package feature_test

import (
	"errors"
	"net/http"
	"testing"

	"app/database/factories"
	"app/services"
	"app/services/connections"
	"app/tests"
)

// The single workspace-scoped OAuth App lookup must keep its ID predicate even
// when the ID is zero, so deleting app 0 cannot remove another app.
func TestOAuthAppDeleteWithZeroIDKeepsExistingApp(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ws := client.Create(factories.Workspace)
	owner := oauthAppMember(t, client, ws.ID, allPermissions(t, client)...)
	browser := client.ActingAs(owner)
	configureOAuthAppForFlow(t, browser, "github", "github-client-id", "github-client-secret", nil)

	browser.From("/console/oauth-apps").Post("/console/oauth-apps/0/delete", nil).AssertStatus(http.StatusNotFound)
	if err := services.From(client.Context()).Connections.DeleteOAuthApp(client.Context(), ws.ID, 0); !errors.Is(err, connections.ErrOAuthAppNotFound) {
		t.Fatalf("delete with ID 0: err = %v, want ErrOAuthAppNotFound", err)
	}
	if _, err := oauthAppByProvider(t, client, ws.ID, "github"); err != nil {
		t.Fatalf("delete with ID 0 removed the workspace's OAuth App: %v", err)
	}
}
