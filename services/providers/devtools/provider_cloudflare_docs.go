package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const cloudflareDocsMCPEndpoint = "https://docs.mcp.cloudflare.com/mcp"

// cloudflareDocsExecutor implements the Cloudflare Docs MCP tool actions and
// the documentation proxy.
type cloudflareDocsExecutor struct {
	client   *http.Client
	endpoint string
}

func NewCloudflareDocsExecutor() *cloudflareDocsExecutor {
	return &cloudflareDocsExecutor{client: http.DefaultClient, endpoint: cloudflareDocsMCPEndpoint}
}

func (e *cloudflareDocsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	toolName := ""
	arguments := map[string]any{}
	switch req.ActionID {
	case "cloudflare_docs.search_cloudflare_documentation":
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		toolName = "search_cloudflare_documentation"
		arguments = map[string]any{"query": strings.TrimSpace(query)}
	case "cloudflare_docs.get_pages_to_workers_migration_guide":
		toolName = "migrate_pages_to_workers_guide"
		arguments = req.Input
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return providers.MCPClient{Client: e.client, Endpoint: e.endpoint, Label: "Cloudflare Docs MCP"}.WithSession(
		ctx,
		func(session *mcp.ClientSession) (any, error) {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
			if err != nil {
				return nil, err
			}
			if result.IsError {
				return nil, providers.MCPToolError("Cloudflare Docs MCP", toolName, result)
			}

			return result, nil
		},
	)
}

// cloudflareDocsProxy forwards caller requests to the Cloudflare Docs MCP
// endpoint, reusing the bounded generic proxy.
type cloudflareDocsProxy struct {
	forward  *providers.HTTPProxyExecutor
	endpoint string
}

func NewCloudflareDocsProxy() *cloudflareDocsProxy {
	return &cloudflareDocsProxy{
		endpoint: cloudflareDocsMCPEndpoint,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(string) map[string]string {
				// Streamable HTTP MCP servers require both media types.
				return map[string]string{"accept": "application/json, text/event-stream"}
			},
		},
	}
}

func (p *cloudflareDocsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.endpoint})
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Cloudflare Docs proxy request is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
