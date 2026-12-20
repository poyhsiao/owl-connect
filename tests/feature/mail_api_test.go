package feature_test

import (
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// BDD misc-services.feature scenario 2: sending mail stays under Runtime Policy.
func TestMailSendEmailIsBlockedByWorkspacePolicy(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	_, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "agent", AllowedActions: []string{"mail.send_email"}})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = services.MailService
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"email":"agent@example.com","authorizationCode":"secret"}`)
	})
	policy := models.RuntimePolicy{WorkspaceID: ws.ID, BlockedActions: db.NewJSON([]string{"mail.send_email"})}
	if err := model.Create(client.Context(), &policy); err != nil {
		t.Fatalf("policy: %v", err)
	}

	resp := client.WithToken(plain).PostJSON("/v1/actions/mail.send_email", map[string]any{
		"input": map[string]any{
			"to":      []any{"bob@example.com"},
			"subject": "Hello",
			"text":    "Body",
		},
	})
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "policy_denied") {
		t.Fatalf("body = %s, want policy_denied", resp.Body)
	}
}

// BDD misc-services.feature scenario 3: mail Connections do not cross workspaces.
func TestMailConnectionDoesNotCrossWorkspaces(t *testing.T) {
	client := tests.New(t)

	a := client.Create(factories.Workspace)
	b := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = a.ID
		c.Provider = services.MailService
		c.Name = "default"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"email":"agent@example.com","authorizationCode":"secret"}`)
	})
	_, plain, err := services.IssueRuntimeToken(client.Context(), b.ID, services.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	resp := client.WithToken(plain).PostJSON("/v1/actions/mail.list_folders", map[string]any{})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "connection_not_found") {
		t.Fatalf("body = %s, want connection_not_found", resp.Body)
	}
}
