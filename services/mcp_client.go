package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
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
	// Timeout bounds one session; zero keeps the shared provider timeout.
	Timeout time.Duration
	// MaxResponseBytes bounds the transport body; zero keeps the shared cap.
	MaxResponseBytes int64
}

// withSession connects to the endpoint, runs one tool interaction, and closes
// the session. contract.RuntimeError values from run pass through unchanged.
func (c mcpClient) withSession(ctx context.Context, run func(*mcp.ClientSession) (any, error)) (any, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = providerRequestTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	limit := c.MaxResponseBytes
	if limit <= 0 {
		limit = providerMaxResponseBytes
	}
	base := http.DefaultTransport
	if c.Client != nil && c.Client.Transport != nil {
		base = c.Client.Transport
	}
	httpClient := &http.Client{Transport: mcpResponseLimitTransport{
		base: mcpHeaderTransport{base: base, headers: c.Headers},
		max:  limit,
	}}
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
		var runtimeError *contract.RuntimeError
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
// mcpResponseLimitTransport fails the read once a response exceeds max bytes.
type mcpResponseLimitTransport struct {
	base http.RoundTripper
	max  int64
}

func (t mcpResponseLimitTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	response.Body = &mcpLimitedBody{reader: io.LimitReader(response.Body, t.max+1), body: response.Body, max: t.max}

	return response, nil
}

type mcpLimitedBody struct {
	reader io.Reader
	body   io.Closer
	max    int64
	read   int64
}

func (b *mcpLimitedBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	b.read += int64(n)
	if b.read > b.max {
		return n, contract.Errorf(contract.ErrProviderRequest, "The MCP response exceeded %d bytes.", b.max)
	}

	return n, err
}

func (b *mcpLimitedBody) Close() error {
	return b.body.Close()
}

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

// mcpContentText returns the first text content of a tool result, bounded.
func mcpContentText(result *mcp.CallToolResult) string {
	for _, content := range result.Content {
		if item, ok := content.(*mcp.TextContent); ok && strings.TrimSpace(item.Text) != "" {
			return truncateRunes(item.Text, 300)
		}
	}
	if len(result.Content) > 0 {
		return truncateRunes(fmt.Sprint(result.Content[0]), 300)
	}

	return "empty error content"
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[:limit])
}

// mcpToolError maps a tool's isError result onto a provider error.
func mcpToolError(label, toolName string, result *mcp.CallToolResult) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s tool %s returned an error: %s", label, toolName, mcpContentText(result))
}

func mcpRequestError(label string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusGatewayTimeout, Message: label + " request timed out."}
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s request failed: %s.", label, err)
}
