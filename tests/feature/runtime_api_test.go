package feature_test

import (
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"

	"go.laravel.com/model"
)

// BDD runtime-api.feature scenarios 1-3 (tests/bdd/runtime-api.feature).

func TestRuntimeAPIExecutesExampleAction(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	_, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "agent"})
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

	resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	})
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, "world") {
		t.Fatalf("body = %s, want echo of input", resp.Body)
	}

	runs, err := model.Query[models.Run]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 1 || runs[0].Status != models.RunSuccess || runs[0].Caller != models.CallerHTTP {
		t.Fatalf("runs = %+v, want one http success", runs)
	}
}

func TestRuntimeAPIRejectsUnauthenticatedAndUnknownAction(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	_, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	// No token at all: rejected by the guard.
	client.PostJSON("/v1/actions/example.echo", map[string]any{}).AssertStatus(401)

	// Unmigrated action is indistinguishable from nonexistent (ADR-0004).
	resp := client.WithToken(plain).PostJSON("/v1/actions/notready.action", map[string]any{})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "action_not_found") {
		t.Fatalf("body = %s, want action_not_found", resp.Body)
	}

	// Catalog list excludes unmigrated providers.
	list := client.WithToken(plain).GetJSON("/v1/providers")
	list.AssertStatus(200)
	if strings.Contains(list.Body, "notready") || strings.Contains(list.Body, "alt_text_generator_ai") {
		t.Fatalf("providers = %s, unmigrated provider leaked", list.Body)
	}
	// Migrated no_auth providers are published once their Go executor exists.
	for _, service := range []string{"allratestoday", "appledb", "arxiv", "biorxiv_medrxiv", "clinicaltrials_gov", "crossref", "crtsh", "datacite", "dealnews", "defillama", "europe_pmc", "fundzwatch", "fxmacrodata", "greynoise", "hackernews", "indiegogo", "itunes_search", "keenable", "lacuna", "linux_do", "npm", "openfda", "openfootball_worldcup", "ossinsight", "osv", "pubmed", "quickchart", "scanmalware", "who_gho", "wttr_in"} {
		if !strings.Contains(list.Body, service) {
			t.Fatalf("providers = %s, want %s", list.Body, service)
		}
	}
}

func TestRuntimeAPITokenCannotUseOtherWorkspaceConnection(t *testing.T) {
	client := tests.New(t)

	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	_, plainA, err := services.IssueRuntimeToken(client.Context(), wsA.ID, services.IssueRuntimeTokenInput{Name: "a"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	// Only workspace B has the example connection.
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = wsB.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	resp := client.WithHeader("Authorization", "Bearer "+plainA).PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "connection_not_found") {
		t.Fatalf("body = %s, want connection_not_found", resp.Body)
	}
	if strings.Contains(resp.Body, "world") {
		t.Fatalf("body = %s, cross-workspace data leaked", resp.Body)
	}
}
