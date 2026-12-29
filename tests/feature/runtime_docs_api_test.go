package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"app/database/factories"
	"app/services/runtime"
	"app/tests"
)

func TestRuntimeOpenAPIDocsAndAgentMarkdown(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	auth := client.WithToken(plain)

	spec := auth.GetJSON("/openapi.json")
	spec.AssertStatus(200)
	var doc map[string]any
	if err := json.Unmarshal([]byte(spec.Body), &doc); err != nil {
		t.Fatalf("decode openapi: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("openapi version = %v", doc["openapi"])
	}
	paths, ok := doc["paths"].(map[string]any)
	if !ok || paths["/v1/actions/{actionId}"] == nil || paths["/v1/actions/search"] == nil || paths["/v1/apps"] == nil || paths["/api/runs"] == nil {
		t.Fatalf("openapi paths missing expected routes: %v", paths)
	}

	scoped := auth.GetJSON("/openapi.json?actionId=trello.add_card_attachment_url")
	scoped.AssertStatus(200)
	if !strings.Contains(scoped.Body, "trello.add_card_attachment_url") {
		t.Fatalf("scoped openapi = %s, want action id", scoped.Body)
	}
	auth.GetJSON("/openapi.json?actionId=missing.action").AssertStatus(404)

	docs := auth.Get("/docs")
	docs.AssertStatus(200)
	if !strings.Contains(docs.Body, "/openapi.json") || !strings.Contains(strings.ToLower(docs.Body), "<!doctype html") {
		t.Fatalf("docs = %s", docs.Body)
	}

	guide := auth.Get("/api/actions/trello.add_card_attachment_url/agent.md")
	guide.AssertStatus(200)
	for _, part := range []string{"trello.add_card_attachment_url", "Input schema", "cardId", "POST /v1/actions/trello.add_card_attachment_url"} {
		if !strings.Contains(guide.Body, part) {
			t.Fatalf("agent.md missing %q: %s", part, guide.Body)
		}
	}
	auth.Get("/api/actions/missing.action/agent.md").AssertStatus(404)

	client.GetJSON("/openapi.json").AssertStatus(401)
	if strings.Contains(client.Get("/docs").Body, "Owl Connect API Reference") {
		t.Fatal("docs exposed without a runtime token")
	}
	client.Get("/api/actions/example.echo/agent.md").AssertStatus(401)
}
