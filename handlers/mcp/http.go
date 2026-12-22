package mcp

import (
	"net/http"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"app/models"
	"app/services"
	mcpsvc "app/services/mcp"
	"app/services/runtime"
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
		token, _ = runtime.AuthenticateRuntimeToken(r.Context(), plain)
	}

	return mcpsvc.NewMCPServer(svc.Runtime, svc.Catalog, token)
}

func tokenFromRequest(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}

	return r.URL.Query().Get("token")
}
