package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
)

// mcpClient is the shared low-level streamable-HTTP MCP client. Providers keep
// their own executors (tool mapping and output shaping) and use this for the
// session lifecycle, header injection, and error wording.
type MCPClient struct {
	Client   *http.Client
	Endpoint string
	Headers  map[string]string
	// Transport selects the MCP wire transport: "sse" for the 2024-11-05 SSE
	// transport, otherwise the streamable-HTTP transport.
	Transport string
	// Label names the provider in error messages.
	Label string
	// Timeout bounds one session; zero keeps the shared provider timeout.
	Timeout time.Duration
	// MaxResponseBytes bounds the transport body; zero keeps the shared cap.
	MaxResponseBytes int64
}

// WithSession connects to the endpoint, runs one tool interaction, and closes
// the session. contract.RuntimeError values from run pass through unchanged.
func (c MCPClient) WithSession(ctx context.Context, run func(*mcp.ClientSession) (any, error)) (any, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = ProviderRequestTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	limit := c.MaxResponseBytes
	if limit <= 0 {
		limit = ProviderMaxResponseBytes
	}
	baseClient := c.Client
	if baseClient == nil {
		baseClient = http.DefaultClient
	}
	policyClient := ProviderHTTPClient(ctx, baseClient)
	base := policyClient.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	endpointURL, _ := url.Parse(c.Endpoint)
	httpClient := &http.Client{
		Transport: MCPResponseLimitTransport{
			base: MCPHeaderTransport{base: base, headers: c.Headers, origin: endpointURL},
			max:  limit,
		},
		CheckRedirect: policyClient.CheckRedirect,
	}
	var transport mcp.Transport = &mcp.StreamableClientTransport{
		Endpoint:             c.Endpoint,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
	}
	if c.Transport == "sse" {
		transport = &mcp.SSEClientTransport{Endpoint: c.Endpoint, HTTPClient: httpClient}
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "owl-connect", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, MCPRequestError(c.label(), err)
	}
	defer func() { _ = session.Close() }()

	out, err := run(session)
	if err != nil {
		var runtimeError *contract.RuntimeError
		if errors.As(err, &runtimeError) {
			return nil, err
		}

		return nil, MCPRequestError(c.label(), err)
	}

	return out, nil
}

func (c MCPClient) label() string {
	if c.Label == "" {
		return "MCP"
	}

	return c.Label
}

// mcpHeaderTransport injects credential headers into every MCP request.
// mcpResponseLimitTransport fails the read once a response exceeds max bytes.
type MCPResponseLimitTransport struct {
	base http.RoundTripper
	max  int64
}

func (t MCPResponseLimitTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	response.Body = &MCPLimitedBody{reader: io.LimitReader(response.Body, t.max+1), body: response.Body, max: t.max}

	return response, nil
}

type MCPLimitedBody struct {
	reader io.Reader
	body   io.Closer
	max    int64
	read   int64
}

func (b *MCPLimitedBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	b.read += int64(n)
	if b.read > b.max {
		return n, contract.Errorf(contract.ErrProviderRequest, "The MCP response exceeded %d bytes.", b.max)
	}

	return n, err
}

func (b *MCPLimitedBody) Close() error {
	return b.body.Close()
}

type MCPHeaderTransport struct {
	base    http.RoundTripper
	headers map[string]string
	origin  *url.URL
}

func (t MCPHeaderTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	// Credential headers only belong to the configured endpoint origin; a
	// cross-origin redirect must not receive them.
	if t.origin != nil && sameOrigin(t.origin, request.URL) {
		for name, value := range t.headers {
			clone.Header.Set(name, value)
		}
	}
	clone.Header.Set("user-agent", ProviderUserAgent)

	return t.base.RoundTrip(clone)
}

// MCPNormalizeValue round-trips MCP structured content through JSON so numeric
// values decode as float64 and match ordinary provider responses.
func MCPNormalizeValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	decoded, err := ProviderJSONValue(raw)
	if err != nil {
		return value
	}

	return decoded
}

// mcpContentText returns the first text content of a tool result, bounded.
func MCPContentText(result *mcp.CallToolResult) string {
	for _, content := range result.Content {
		if item, ok := content.(*mcp.TextContent); ok && strings.TrimSpace(item.Text) != "" {
			return TruncateRunes(item.Text, 300)
		}
	}
	if len(result.Content) > 0 {
		return TruncateRunes(fmt.Sprint(result.Content[0]), 300)
	}

	return "empty error content"
}

func TruncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[:limit])
}

// mcpToolError maps a tool's isError result onto a provider error.
func MCPToolError(label, toolName string, result *mcp.CallToolResult) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s tool %s returned an error: %s", label, toolName, MCPContentText(result))
}

func MCPRequestError(label string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusGatewayTimeout, Message: label + " request timed out."}
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s request failed: %s.", label, err)
}
