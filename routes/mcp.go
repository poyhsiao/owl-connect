package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/mcp"
	runtimehandler "app/handlers/runtime"
)

// MCP registers the stateless streamable and legacy SSE MCP endpoints.
func MCP(route *routing.Router, _ *config.Config) {
	route.Handle("/mcp", mcp.StreamableHTTP()).Timeout(0)
	route.Handle("/mcp/sse", mcp.SSE()).Timeout(0)
	route.Middleware(runtimehandler.Guard()).Get("/mcp/tools", mcp.Tools)
}
