package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const mcdonaldsCnMcpEndpoint = "https://mcp.mcd.cn"

// mcdonaldsCnMcpExecutor implements the McDonald's China MCP tool actions.
type mcdonaldsCnMcpExecutor struct {
	client  *http.Client
	baseURL string
}

func newMcdonaldsCnMcpExecutor() *mcdonaldsCnMcpExecutor {
	return &mcdonaldsCnMcpExecutor{client: http.DefaultClient, baseURL: mcdonaldsCnMcpEndpoint}
}

func (e *mcdonaldsCnMcpExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "McDonald's China MCP", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var run func(*mcp.ClientSession) (any, error)
	switch req.ActionID {
	case "mcdonalds_cn_mcp.list_tools":
		run = func(session *mcp.ClientSession) (any, error) {
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(result.Tools))
			for _, tool := range result.Tools {
				summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
				if tool.Description != "" {
					summary["description"] = tool.Description
				}
				if tool.Annotations != nil {
					summary["annotations"] = tool.Annotations
				}
				tools = append(tools, summary)
			}

			return map[string]any{"tools": tools}, nil
		}
	case "mcdonalds_cn_mcp.call_tool":
		toolName, err := providerInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		arguments := map[string]any{}
		if value, exists := req.Input["arguments"]; exists && value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, runtimeErr(ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
		run = func(session *mcp.ClientSession) (any, error) {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
			if err != nil {
				return nil, err
			}
			if result.IsError {
				return nil, runtimeErr(ErrProviderRequest, "McDonald's China MCP tool %s returned an error: %s", toolName, mcdonaldsMcpContent(result))
			}
			if result.StructuredContent != nil {
				return map[string]any{"result": result.StructuredContent}, nil
			}

			return map[string]any{"result": result}, nil
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return e.withSession(ctx, auth, run)
}

func (e *mcdonaldsCnMcpExecutor) withSession(
	ctx context.Context,
	auth apiKeyAuth,
	run func(*mcp.ClientSession) (any, error),
) (any, error) {
	base := e.client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	httpClient := &http.Client{
		Transport: mcpHeaderTransport{base: base, name: auth.HeaderName, value: auth.HeaderValue},
	}
	transport := &mcp.StreamableClientTransport{
		Endpoint:             e.baseURL,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "owl-connect", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, mcdonaldsMcpError(err)
	}
	defer func() { _ = session.Close() }()

	out, err := run(session)
	if err != nil {
		if _, ok := err.(*RuntimeError); ok {
			return nil, err
		}

		return nil, mcdonaldsMcpError(err)
	}

	return out, nil
}

func mcdonaldsMcpError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &RuntimeError{Code: "provider_error", Status: http.StatusGatewayTimeout, Message: "McDonald's China MCP request timed out."}
	}

	return runtimeErr(ErrProviderRequest, "McDonald's China MCP request failed: %s.", err)
}

func mcdonaldsMcpContent(result *mcp.CallToolResult) string {
	var parts []string
	for _, content := range result.Content {
		switch item := content.(type) {
		case *mcp.TextContent:
			parts = append(parts, item.Text)
		case *mcp.EmbeddedResource:
			if item.Resource != nil {
				parts = append(parts, item.Resource.URI)
			}
		case *mcp.ResourceLink:
			parts = append(parts, item.URI)
		default:
			parts = append(parts, fmt.Sprint(content))
		}
	}
	text := strings.Join(parts, "; ")
	if text == "" {
		return "empty error content"
	}
	if len(text) > 300 {
		text = text[:300]
	}

	return text
}

// mcpHeaderTransport injects one credential header into every MCP request.
type mcpHeaderTransport struct {
	base        http.RoundTripper
	name, value string
}

func (t mcpHeaderTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set(t.name, t.value)
	clone.Header.Set("user-agent", providerUserAgent)

	return t.base.RoundTrip(clone)
}
