package mcp

import (
	"net/http"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	mcpsvc "app/services/mcp"
	runtimesvc "app/services/runtime"
)

// StreamableHTTP serves POST /mcp using the stateless MCP transport.
func StreamableHTTP() http.Handler {
	return sdkmcp.NewStreamableHTTPHandler(serverFor, &sdkmcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
}

// SSE serves the legacy /mcp/sse transport (GET to connect, POST to message).
func SSE() http.Handler {
	return sdkmcp.NewSSEHandler(serverFor, nil)
}

func serverFor(r *http.Request) *sdkmcp.Server {
	svc := services.From(r.Context())
	var token *models.RuntimeToken
	if plain := tokenFromRequest(r); plain != "" {
		token, _ = runtimesvc.AuthenticateRuntimeToken(r.Context(), plain)
	}

	return mcpsvc.NewMCPServer(svc.Runtime, svc.Catalog, token)
}

// Tools handles GET /mcp/tools: the public discovery list of MCP tools.
func Tools(r *web.Request) *web.Response {
	plain := tokenFromRequest(r.Request)
	if plain == "" {
		return web.Abort(http.StatusUnauthorized)
	}
	if _, err := runtimesvc.AuthenticateRuntimeToken(r, plain); err != nil {
		return web.Abort(http.StatusUnauthorized)
	}

	return web.JSON(map[string]any{"tools": mcpsvc.ToolSummaries()})
}

func tokenFromRequest(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}

	return r.URL.Query().Get("token")
}
