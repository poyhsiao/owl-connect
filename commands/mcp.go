package commands

import (
	"context"
	"flag"
	"os"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/console"

	"app/models"
	"app/services"
	"app/services/mcp"
	"app/services/runtime"
)

// MCPServe serves the same tool set over MCP stdio.
type MCPServe struct {
	token string
}

func (*MCPServe) Name() string { return "mcp:serve" }

func (*MCPServe) Description() string { return "Serve Owl Connect tools over MCP stdio" }

func (*MCPServe) LongRunning() bool { return true }

func (c *MCPServe) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.token, "token", "", "Runtime Token (default OWL_MCP_TOKEN)")
}

func (c *MCPServe) Run(ctx context.Context, _ *console.Console) error {
	plain := c.token
	if plain == "" {
		plain = os.Getenv("OWL_MCP_TOKEN")
	}

	svc := services.From(ctx)
	var token *models.RuntimeToken
	if plain != "" {
		token, _ = runtime.AuthenticateRuntimeToken(ctx, plain)
	}

	return mcp.NewMCPServer(svc.Runtime, svc.Catalog, token).Run(ctx, &sdkmcp.StdioTransport{})
}
