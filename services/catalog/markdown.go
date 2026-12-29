package catalog

import (
	"encoding/json"
	"fmt"
	"strings"

	"app/services/contract"
)

// RenderActionMarkdown renders the agent-facing guide for one action. Both the
// HTTP agent.md endpoint and the MCP get_action_guide tool use this text.
func RenderActionMarkdown(action contract.ActionDefinition, provider *contract.Provider) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", action.ID)
	if action.Description != "" {
		fmt.Fprintf(&b, "%s\n\n", action.Description)
	}
	fmt.Fprintf(&b, "- Service: `%s`\n", action.Service)
	if provider != nil {
		authTypes := make([]string, 0, len(provider.AuthTypes))
		for _, t := range provider.AuthTypes {
			authTypes = append(authTypes, string(t))
		}
		fmt.Fprintf(&b, "- Auth types: %s\n", strings.Join(authTypes, ", "))
	}
	if action.OperationType != "" {
		fmt.Fprintf(&b, "- Operation: `%s`\n", action.OperationType)
	}
	if len(action.RequiredScopes) > 0 {
		fmt.Fprintf(&b, "- Required scopes: %s\n", strings.Join(action.RequiredScopes, ", "))
	}
	if len(action.ProviderPermissions) > 0 {
		fmt.Fprintf(&b, "- Provider permissions: %s\n", strings.Join(action.ProviderPermissions, ", "))
	}
	b.WriteString("\n## Execute\n\n")
	fmt.Fprintf(&b, "POST `/v1/actions/%s` with `Authorization: Bearer <runtime-token>` and an optional `Idempotency-Key` header:\n\n", action.ID)
	fmt.Fprintf(&b, "```bash\ncurl -X POST /v1/actions/%s \\\n  -H 'Authorization: Bearer <runtime-token>' \\\n  -H 'Content-Type: application/json' \\\n  -d '{\"input\":{}}'\n```\n\n", action.ID)
	writeJSONSection(&b, "Input schema", action.InputSchema)
	writeJSONSection(&b, "Output schema", action.OutputSchema)
	if len(action.FollowUpActions) > 0 {
		b.WriteString("## Follow-up actions\n\n")
		for _, id := range action.FollowUpActions {
			fmt.Fprintf(&b, "- `%s`\n", id)
		}
		b.WriteString("\n")
	}
	if action.AsyncLifecycle != nil {
		fmt.Fprintf(&b, "## Async lifecycle\n\nStart `%s`, poll `%s`.\n\n", action.AsyncLifecycle.StartActionID, action.AsyncLifecycle.StatusActionID)
	}
	b.WriteString("Workspace runtime policy and token grants are enforced on every execution.\n")

	return b.String()
}

func writeJSONSection(b *strings.Builder, title string, schema map[string]any) {
	b.WriteString("## " + title + "\n\n")
	if len(schema) == 0 {
		b.WriteString("No schema declared.\n\n")
		return
	}
	encoded, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		b.WriteString("No schema declared.\n\n")
		return
	}
	b.WriteString("```json\n")
	b.Write(encoded)
	b.WriteString("\n```\n\n")
}
