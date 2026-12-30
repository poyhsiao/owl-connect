package providertest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

// ProxyTestContext returns an application context for HTTPProxyExecutor tests.
func ProxyTestContext(t *testing.T) context.Context {
	t.Helper()

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))

	return contract.WithEgressResolve(laraveltest.New(t, laravel.Options{Config: cfg}).Context(), PublicResolve)
}

// PublicResolve satisfies proxy host checks while letting the transport reach
// a loopback test server.
func PublicResolve(string) ([]net.IP, error) {
	return []net.IP{net.ParseIP("93.184.216.34")}, nil
}

func AssertRuntimeCode(t *testing.T, err error, code string) {
	t.Helper()

	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Code != code {
		t.Fatalf("error = %v, want runtime code %q", err, code)
	}
}

func RequireRuntimeStatus(t *testing.T, err error, code string, status int) {
	t.Helper()

	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) {
		t.Fatalf("error = %v, want a contract.RuntimeError", err)
	}
	if runtimeError.Code != code || runtimeError.Status != status {
		t.Fatalf("error = %s/%d, want %s/%d (%s)", runtimeError.Code, runtimeError.Status, code, status, runtimeError.Message)
	}
}

func NewProviderTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

// MCPTestTool describes one fake MCP tool exposed by NewMCPTestServer.
type MCPTestTool struct {
	Structured any
	Text       string
	IsError    bool
}

// AppleTestPrivateKey is a throwaway EC P-256 PKCS#8 key for tests of Apple
// ES256 JWT authentication (with escaped literal "\n" line breaks).
const AppleTestPrivateKey = "-----BEGIN PRIVATE KEY-----\\nMIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgJe5Tefvp78Wmb9hC\\ndJYDT6Aoc/a9M1Kf8uN2RA7/EqahRANCAATEUqg5IdwxX6SHMuLCJSY84s135FgS\\nDJdzpkbvIWShr+4zdjEEBlE2YxY1uLDtSxN7fE0ywOlmgKBK1PZtVD4R\\n-----END PRIVATE KEY-----"

// NewMCPTestServer serves a streamable-HTTP MCP server with the given tools.
func NewMCPTestServer(t *testing.T, tools map[string]MCPTestTool, before http.HandlerFunc) *httptest.Server {
	t.Helper()

	mcpServer := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fake-mcp", Version: "1.0"}, nil)
	for name, spec := range tools {
		tool := &mcpsdk.Tool{Name: name, InputSchema: map[string]any{"type": "object"}}
		current := spec
		mcpServer.AddTool(tool, func(_ context.Context, _ *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
			result := &mcpsdk.CallToolResult{IsError: current.IsError, StructuredContent: current.Structured}
			if current.Text != "" {
				result.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: current.Text}}
			}
			return result, nil
		})
	}
	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return mcpServer }, nil)
	server := NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if before != nil {
			before(w, r)
		}
		handler.ServeHTTP(w, r)
	})
	return server
}
