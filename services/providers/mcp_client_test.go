package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/providers/providertest"
)

func TestMCPContentTextUsesFirstTextPart(t *testing.T) {
	t.Parallel()
	result := &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: "first"},
		&mcp.TextContent{Text: "second"},
	}}
	if got := MCPContentText(result); got != "first" {
		t.Fatalf("content = %q, want first", got)
	}
	long := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("中", 400)}}}
	got := MCPContentText(long)
	if len([]rune(got)) != 300 {
		t.Fatalf("truncated runes = %d", len([]rune(got)))
	}
}

func TestMCPClientMapsConnectFailures(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	client := MCPClient{Client: server.Client(), Endpoint: server.URL, Label: "Test"}
	_, err := client.WithSession(context.Background(), func(*mcp.ClientSession) (any, error) { return nil, nil })
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestMCPClientMapsInvalidJSONResponse(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,`)
	}))
	t.Cleanup(server.Close)
	client := MCPClient{Client: server.Client(), Endpoint: server.URL, Label: "Test"}
	_, err := client.WithSession(context.Background(), func(*mcp.ClientSession) (any, error) { return nil, nil })
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestMCPClientMapsToolErrorToProviderError(t *testing.T) {
	t.Parallel()
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-mcp", Version: "1.0"}, nil)
	server.AddTool(
		&mcp.Tool{Name: "fail", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{
				&mcp.TextContent{Text: "first text"},
				&mcp.TextContent{Text: "second text"},
			}}, nil
		},
	)
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(httpServer.Close)
	client := MCPClient{Client: httpServer.Client(), Endpoint: httpServer.URL, Label: "Test"}
	_, err := client.WithSession(context.Background(), func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "fail"})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, MCPToolError("Test", "fail", result)
		}

		return result, nil
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "first text") || strings.Contains(err.Error(), "second text") {
		t.Fatalf("error = %v, want only the first text content", err)
	}
}

func TestMCPClientTimesOut(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })
	client := MCPClient{Client: server.Client(), Endpoint: server.URL, Label: "Test", Timeout: 50 * time.Millisecond}
	_, err := client.WithSession(context.Background(), func(*mcp.ClientSession) (any, error) { return nil, nil })
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

type stubRoundTripper struct{ body string }

func (s stubRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(s.body))}, nil
}

func TestMCPResponseLimitTransport(t *testing.T) {
	t.Parallel()
	request, err := http.NewRequest(http.MethodGet, "http://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := (MCPResponseLimitTransport{base: stubRoundTripper{body: "0123456789"}, max: 4}).RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(response.Body); err == nil {
		t.Fatal("want the response limit error")
	}
}
