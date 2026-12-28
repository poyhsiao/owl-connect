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

const cloudflareMcpEndpoint = "https://mcp.cloudflare.com/mcp"

var cloudflareMcpRequired = map[string][]string{
	"cloudflare_mcp.docs":    {"query"},
	"cloudflare_mcp.execute": {"code"},
	"cloudflare_mcp.search":  {"code"},
}

type cloudflareMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewCloudflareMcpExecutor() *cloudflareMcpExecutor {
	return &cloudflareMcpExecutor{client: http.DefaultClient, endpoint: cloudflareMcpEndpoint}
}

func (e *cloudflareMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, _, _, err := providers.ProviderOAuthCredential(req.Credentials, "Cloudflare MCP")
	if err != nil {
		return nil, err
	}
	toolName := strings.TrimPrefix(req.ActionID, "cloudflare_mcp.")
	required, known := cloudflareMcpRequired[req.ActionID]
	if !known {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range required {
		if _, err := providers.ProviderInputString(input, field); err != nil {
			return nil, err
		}
	}

	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{"authorization": "Bearer " + secret},
		Label:    "Cloudflare MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: input})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("Cloudflare MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return result.StructuredContent, nil
		}
		var texts []string
		for _, content := range result.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				texts = append(texts, text.Text)
			}
		}
		if len(texts) == 1 {
			var decoded any
			if err := json.Unmarshal([]byte(texts[0]), &decoded); err == nil {
				return decoded, nil
			}
			return texts[0], nil
		}
		if len(texts) > 0 {
			return texts[0], nil
		}
		return map[string]any{}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return out, nil
}
