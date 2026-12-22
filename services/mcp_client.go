package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpClient is the shared low-level streamable-HTTP MCP client. Providers keep
// their own executors (tool mapping and output shaping) and use this for the
// session lifecycle, header injection, and error wording.
type mcpClient struct {
	Client   *http.Client
	Endpoint string
	Headers  map[string]string
	// Label names the provider in error messages.
	Label string
}

// withSession connects to the endpoint, runs one tool interaction, and closes
// the session. RuntimeError values from run pass through unchanged.
func (c mcpClient) withSession(ctx context.Context, run func(*mcp.ClientSession) (any, error)) (any, error) {
	base := http.DefaultTransport
	if c.Client != nil && c.Client.Transport != nil {
		base = c.Client.Transport
	}
	httpClient := &http.Client{Transport: mcpHeaderTransport{base: base, headers: c.Headers}}
	transport := &mcp.StreamableClientTransport{
		Endpoint:             c.Endpoint,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "owl-connect", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, mcpRequestError(c.label(), err)
	}
	defer func() { _ = session.Close() }()

	out, err := run(session)
	if err != nil {
		var runtimeError *RuntimeError
		if errors.As(err, &runtimeError) {
			return nil, err
		}

		return nil, mcpRequestError(c.label(), err)
	}

	return out, nil
}

func (c mcpClient) label() string {
	if c.Label == "" {
		return "MCP"
	}

	return c.Label
}

// mcpHeaderTransport injects credential headers into every MCP request.
type mcpHeaderTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t mcpHeaderTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	for name, value := range t.headers {
		clone.Header.Set(name, value)
	}
	clone.Header.Set("user-agent", providerUserAgent)

	return t.base.RoundTrip(clone)
}

// mcpContentText flattens a tool result's content into one bounded message.
func mcpContentText(result *mcp.CallToolResult) string {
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

// mcpToolError maps a tool's isError result onto a provider error.
func mcpToolError(label, toolName string, result *mcp.CallToolResult) error {
	return runtimeErr(ErrProviderRequest, "%s tool %s returned an error: %s", label, toolName, mcpContentText(result))
}

func mcpRequestError(label string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &RuntimeError{Code: "provider_error", Status: http.StatusGatewayTimeout, Message: label + " request timed out."}
	}

	return runtimeErr(ErrProviderRequest, "%s request failed: %s.", label, err)
}
