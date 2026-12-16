# Playwright MCP

Connects the official Microsoft Playwright MCP server so the agent can drive a real browser.

- Server: `npx -y @playwright/mcp@latest` (stdio transport)
- Tools exposed as `mcp__playwright__*` (browser navigate, click, snapshot, screenshot, etc.)
- Use for verifying Inertia/React pages rendered by the Laravel for Go app, and for E2E debugging.

The server launches its own browser instance; no credentials are required by default.
