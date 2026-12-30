package runtime

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/services"
	"app/services/catalog"
	"app/services/contract"
)

// OpenAPI serves GET /openapi.json: an OpenAPI 3.1 description of this
// deployment's runtime API surface, narrowed to one action with ?actionId=.
func OpenAPI(r *web.Request) *web.Response {
	doc, err := openAPIDoc(r)
	if err != nil {
		return failRuntime(err)
	}

	return web.JSON(doc)
}

func openAPIDoc(r *web.Request) (map[string]any, error) {
	svc := services.From(r)
	paths := map[string]any{
		"/v1/providers":                                 map[string]any{"get": operation("List providers", "providers")},
		"/v1/providers/{service}":                       map[string]any{"get": operation("Get provider", "providers")},
		"/v1/providers/{service}/setup":                 map[string]any{"get": operation("Get provider setup", "providers")},
		"/v1/actions":                                   map[string]any{"get": operation("List actions", "actions")},
		"/v1/actions/search":                            map[string]any{"get": operation("Search actions", "actions")},
		"/v1/actions/{actionId}":                        map[string]any{"get": operation("Get action", "actions")},
		"/v1/apps":                                      map[string]any{"get": operation("List connected apps", "apps")},
		"/v1/apps/authenticated":                        map[string]any{"get": operation("List authenticated app services", "apps")},
		"/v1/apps/services/{service}":                   map[string]any{"get": operation("List connected apps by service", "apps")},
		"/v1/connections":                               map[string]any{"get": operation("List connections", "connections")},
		"/v1/connections/by-id/{appId}":                 map[string]any{"get": operation("Get connection", "connections")},
		"/v1/connection-requests/{connectionRequestId}": map[string]any{"get": operation("Get connection request", "connections")},
		"/v1/proxy/{service}":                           map[string]any{"post": operation("Proxy provider request", "proxy")},
		"/api/actions/{actionId}/agent.md":              map[string]any{"get": operation("Get action agent guide", "docs")},
		"/api/runs":                                     map[string]any{"get": operation("List runs", "runs")},
		"/api/runs/{id}":                                map[string]any{"get": operation("Get run", "runs")},
		"/api/runtime-policy":                           map[string]any{"get": operation("Get runtime policy", "policy")},
		"/api/oauth/managed-project": map[string]any{
			"get":    operation("Get managed project state", "saas"),
			"put":    operation("Configure managed project", "saas"),
			"delete": operation("Remove managed project", "saas"),
		},
		"/api/oauth/managed-project/provider-configs": map[string]any{"get": operation("Discover provider configurations", "saas")},
		"/api/oauth/sources/{service}": map[string]any{
			"get": operation("Get OAuth source", "saas"),
			"put": operation("Set OAuth source", "saas"),
		},
		"/api/marketplace": map[string]any{
			"get":    operation("Get Marketplace state", "marketplace"),
			"put":    operation("Configure Marketplace", "marketplace"),
			"patch":  operation("Update Marketplace", "marketplace"),
			"delete": operation("Remove Marketplace configuration", "marketplace"),
		},
		"/api/marketplace/discovery":          map[string]any{"get": operation("Get default Marketplace discovery", "marketplace")},
		"/api/provider-preferences":           map[string]any{"get": operation("List Marketplace provider preferences", "marketplace")},
		"/api/provider-preferences/{service}": map[string]any{"patch": operation("Update Marketplace provider preference", "marketplace")},
		"/mcp/tools":                          map[string]any{"get": operation("List MCP tools", "mcp")},
	}

	actionID := strings.TrimSpace(r.URL.Query().Get("actionId"))
	if actionID != "" {
		action, provider, ok := svc.Catalog.Action(actionID)
		if !ok {
			return nil, contract.ErrActionNotFound
		}
		paths["/v1/actions/"+action.ID] = map[string]any{"post": actionOperation(action, provider)}
		delete(paths, "/v1/actions/{actionId}")
	} else {
		paths["/v1/actions/{actionId}"] = map[string]any{
			"get":  operation("Get action", "actions"),
			"post": operation("Execute action", "actions"),
		}
	}
	addPathParameters(paths)

	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Owl Connect Runtime API",
			"version":     "1.0.0",
			"description": "Runtime token authenticated API. Only migrated providers appear in the catalog (ADR-0004).",
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearer": map[string]any{"type": "http", "scheme": "bearer", "description": "Runtime token issued by the Workspace."},
			},
		},
		"security": []any{map[string]any{"bearer": []any{}}},
		"paths":    paths,
	}

	return doc, nil
}

// addPathParameters declares every {variable} in a path as a required string
// path parameter, as OpenAPI 3.1 requires.
func addPathParameters(paths map[string]any) {
	for path, raw := range paths {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		params := make([]any, 0)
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
			if name == "" {
				continue
			}
			params = append(params, map[string]any{
				"name":     name,
				"in":       "path",
				"required": true,
				"schema":   map[string]any{"type": "string"},
			})
		}
		if len(params) > 0 {
			item["parameters"] = params
		}
	}
}

func schemaOrEmpty(schema map[string]any) map[string]any {
	if len(schema) == 0 {
		return map[string]any{}
	}

	return schema
}

func operation(summary, tag string) map[string]any {
	return map[string]any{
		"summary": summary,
		"tags":    []string{tag},
		"responses": map[string]any{
			"200": map[string]any{"description": "OK"},
			"401": map[string]any{"description": "Unauthorized"},
		},
	}
}

func actionOperation(action contract.ActionDefinition, provider *contract.Provider) map[string]any {
	op := operation("Execute "+action.ID, "actions")
	op["description"] = action.Description
	op["requestBody"] = map[string]any{
		"required": true,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": executionRequestSchema(action),
			},
		},
	}
	op["responses"].(map[string]any)["200"] = map[string]any{
		"description": "Action output",
		"content": map[string]any{
			"application/json": map[string]any{"schema": schemaOrEmpty(action.OutputSchema)},
		},
	}
	if provider != nil {
		op["x-service"] = provider.Service
		op["x-auth-types"] = provider.AuthTypes
	}

	return op
}

// executionRequestSchema describes the POST /v1/actions/{actionId} wrapper,
// which carries the action's input alongside optional connection selectors.
func executionRequestSchema(action contract.ActionDefinition) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"input":          schemaOrEmpty(action.InputSchema),
			"connection":     map[string]any{"type": "string"},
			"connectionName": map[string]any{"type": "string"},
			"alias":          map[string]any{"type": "string"},
			"connectionId":   map[string]any{"type": "string"},
		},
	}
}

// Docs serves GET /docs: a standalone HTML reference rendered from the
// OpenAPI document (no client-side fetch, so it works offline).
func Docs(r *web.Request) *web.Response {
	doc, err := openAPIDoc(r)
	if err != nil {
		return failRuntime(err)
	}
	var rows strings.Builder
	paths, _ := doc["paths"].(map[string]any)
	for path, methods := range paths {
		ops, _ := methods.(map[string]any)
		for method, raw := range ops {
			if method == "parameters" {
				continue
			}
			op, _ := raw.(map[string]any)
			summary, _ := op["summary"].(string)
			fmt.Fprintf(&rows, "<tr><td><code>%s</code></td><td><code>%s</code></td><td>%s</td></tr>",
				html.EscapeString(strings.ToUpper(method)), html.EscapeString(path), html.EscapeString(summary))
		}
	}
	page := `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Owl Connect API Reference</title>
<style>body{font-family:system-ui,sans-serif;margin:2rem auto;max-width:960px;line-height:1.5;color:#1b1f24}
code{background:#f4f6f8;border-radius:4px;padding:.1rem .3rem}table{border-collapse:collapse;width:100%}
th,td{border:1px solid #d8dee4;padding:.5rem;text-align:left}th{background:#f4f6f8}</style></head>
<body><h1>Owl Connect API Reference</h1>
<p>OpenAPI document: <a href="/openapi.json">/openapi.json</a>. Authenticate with <code>Authorization: Bearer &lt;runtime-token&gt;</code>.</p>
<table><thead><tr><th>Method</th><th>Path</th><th>Summary</th></tr></thead><tbody>` + rows.String() + `</tbody></table>
</body></html>`
	resp := web.Text(page)
	resp.Header.Set("Content-Type", "text/html; charset=utf-8")

	return resp
}

// AgentMarkdown serves GET /api/actions/{actionId}/agent.md.
func AgentMarkdown(r *web.Request) *web.Response {
	action, provider, ok := services.From(r).Catalog.Action(r.PathValue("actionId"))
	if !ok {
		return failRuntime(contract.ErrActionNotFound)
	}

	guide := catalog.RenderActionMarkdown(action, provider)

	resp := web.Text(guide)
	resp.Header.Set("Content-Type", "text/markdown; charset=utf-8")
	resp.Status = http.StatusOK

	return resp
}
