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
	defaultActionPath, ok := paths["/v1/actions/{actionId}"].(map[string]any)
	if !ok || defaultActionPath["get"] == nil || defaultActionPath["post"] == nil {
		t.Fatalf("action path = %v, want GET and POST operations", defaultActionPath)
	}
	for path, raw := range paths {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("path %s is not an object: %v", path, raw)
		}
		params, _ := item["parameters"].([]any)
		declared := make(map[string]bool, len(params))
		for _, rawParam := range params {
			param, _ := rawParam.(map[string]any)
			if name, _ := param["name"].(string); name != "" {
				if param["in"] != "path" || param["required"] != true {
					t.Fatalf("path %s parameter %s = %v, want required path parameter", path, name, param)
				}
				declared[name] = true
			}
		}
		for rest := path; ; {
			start := strings.IndexByte(rest, '{')
			if start < 0 {
				break
			}
			rest = rest[start+1:]
			end := strings.IndexByte(rest, '}')
			if end < 0 {
				break
			}
			name := rest[:end]
			rest = rest[end+1:]
			if !declared[name] {
				t.Fatalf("path %s does not declare parameter %q", path, name)
			}
		}
	}

	scoped := auth.GetJSON("/openapi.json?actionId=trello.add_card_attachment_url")
	scoped.AssertStatus(200)
	var scopedDoc map[string]any
	if err := json.Unmarshal([]byte(scoped.Body), &scopedDoc); err != nil {
		t.Fatalf("decode scoped openapi: %v", err)
	}
	actionPath, ok := scopedDoc["paths"].(map[string]any)["/v1/actions/trello.add_card_attachment_url"].(map[string]any)
	if !ok || actionPath["post"] == nil {
		t.Fatalf("scoped openapi path is not an OpenAPI Path Item: %s", scoped.Body)
	}
	post := actionPath["post"].(map[string]any)
	requestSchema := post["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	props, ok := requestSchema["properties"].(map[string]any)
	if !ok || props["input"] == nil || props["connectionName"] == nil {
		t.Fatalf("execution request schema = %v, want wrapper with input and connectionName", requestSchema)
	}
	auth.GetJSON("/openapi.json?actionId=missing.action").AssertStatus(404)

	docs := auth.Get("/docs")
	docs.AssertStatus(200)
	for _, part := range []string{"<!doctype html", "/openapi.json", "/v1/actions/search", "Search actions"} {
		if !strings.Contains(docs.Body, part) {
			t.Fatalf("docs missing %q: %s", part, docs.Body)
		}
	}
	if strings.Contains(docs.Body, "<code>PARAMETERS</code>") {
		t.Fatalf("docs rendered path metadata as a method row")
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
