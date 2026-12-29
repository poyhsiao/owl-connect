package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"app/database/factories"
	"app/handlers/mcp"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

// sseRecorder is a non-blocking http.ResponseWriter for the SSE handshake:
// the handler keeps the request open until its context ends, so the test
// reads what was written while it waits.
type sseRecorder struct {
	mu     sync.Mutex
	header http.Header
	status int
	body   bytes.Buffer
}

func newSSERecorder() *sseRecorder { return &sseRecorder{header: http.Header{}} }

func (w *sseRecorder) Header() http.Header { return w.header }

func (w *sseRecorder) WriteHeader(status int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.status = status
}

func (w *sseRecorder) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == 0 {
		w.status = http.StatusOK
	}

	return w.body.Write(p)
}

func (w *sseRecorder) Flush() {}

func (w *sseRecorder) snapshot() (int, string, http.Header) {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.status, w.body.String(), w.header.Clone()
}

// waitForSSEEvent waits until the stream holds an event with this name and
// returns its data line.
func waitForSSEEvent(t *testing.T, recorder *sseRecorder, name string) string {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, body, _ := recorder.snapshot()
		if data, ok := sseEvent(body, name); ok {
			return data
		}
		time.Sleep(10 * time.Millisecond)
	}

	_, body, _ := recorder.snapshot()
	t.Fatalf("no %q event in stream %q", name, body)

	return ""
}

// sseEvent returns the data of the first event with this name.
func sseEvent(body, name string) (string, bool) {
	for _, block := range strings.Split(body, "\n\n") {
		lines := strings.Split(block, "\n")
		if len(lines) >= 2 && lines[0] == "event: "+name && strings.HasPrefix(lines[1], "data: ") {
			return strings.TrimPrefix(lines[1], "data: "), true
		}
	}

	return "", false
}

const initializeRequest = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"feature-test","version":"1"}}}`

// connectSSE starts a hanging GET and returns the stream together with the
// session endpoint it announces.
func connectSSE(t *testing.T, client *laraveltest.Client, handler http.Handler, token string) (*sseRecorder, context.CancelFunc) {
	t.Helper()

	ctx, cancel := context.WithCancel(client.Context())
	recorder := newSSERecorder()
	request := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil).WithContext(ctx)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	go handler.ServeHTTP(recorder, request)
	waitForSSEEvent(t, recorder, "endpoint")

	return recorder, cancel
}

// postSSE sends one JSON-RPC message to the session endpoint.
func postSSE(t *testing.T, handler http.Handler, endpoint, body, token string) int {
	t.Helper()

	request := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	return recorder.Code
}

// initializeResult decodes a JSON-RPC response and returns its result.
func initializeResult(t *testing.T, data string) json.RawMessage {
	t.Helper()

	var response struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal([]byte(data), &response); err != nil {
		t.Fatalf("decode response %q: %v", data, err)
	}
	if response.ID != 1 {
		t.Fatalf("response id = %d, want 1", response.ID)
	}
	if len(response.Error) > 0 && string(response.Error) != "null" {
		t.Fatalf("initialize error = %s", response.Error)
	}

	return response.Result
}

// initializeOverSSE runs initialize against a fresh SSE session and returns
// the result.
func initializeOverSSE(t *testing.T, client *laraveltest.Client, token string) json.RawMessage {
	t.Helper()

	handler := mcp.SSE()
	recorder, cancel := connectSSE(t, client, handler, token)
	defer cancel()
	endpoint := sseEventEndpoint(t, recorder)
	if status := postSSE(t, handler, endpoint, initializeRequest, token); status != http.StatusAccepted {
		t.Fatalf("initialize POST status = %d, want 202", status)
	}

	return initializeResult(t, waitForSSEEvent(t, recorder, "message"))
}

// initializeOverStreamableHTTP runs the same initialize against /mcp.
func initializeOverStreamableHTTP(t *testing.T, client *laraveltest.Client, token string) json.RawMessage {
	t.Helper()

	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initializeRequest)).WithContext(client.Context())
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	mcp.StreamableHTTP().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("initialize status = %d, body = %s", recorder.Code, recorder.Body.String())
	}

	return initializeResult(t, recorder.Body.String())
}

// waitForRPC waits for the JSON-RPC response with this id on the stream and
// returns its result and error members.
func waitForRPC(t *testing.T, recorder *sseRecorder, id int) (json.RawMessage, json.RawMessage) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, body, _ := recorder.snapshot()
		for _, block := range strings.Split(body, "\n\n") {
			lines := strings.Split(block, "\n")
			if len(lines) < 2 || lines[0] != "event: message" || !strings.HasPrefix(lines[1], "data: ") {
				continue
			}
			var response struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &response); err != nil || response.ID != id {
				continue
			}

			return response.Result, response.Error
		}
		time.Sleep(10 * time.Millisecond)
	}

	_, body, _ := recorder.snapshot()
	t.Fatalf("no response with id %d in stream %q", id, body)

	return nil, nil
}

func sseEventEndpoint(t *testing.T, recorder *sseRecorder) string {
	t.Helper()

	_, body, _ := recorder.snapshot()
	endpoint, ok := sseEvent(body, "endpoint")
	if !ok || !strings.Contains(endpoint, "sessionid=") {
		t.Fatalf("endpoint = %q (body %q), want a session endpoint", endpoint, body)
	}

	return endpoint
}

// The SSE transport connects and announces its message endpoint as the first
// event.
func TestMCPSSEConnectsAndAnnouncesEndpoint(t *testing.T) {
	app := tests.New(t)
	ctx, cancel := context.WithCancel(app.Context())
	defer cancel()

	recorder := newSSERecorder()
	request := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		mcp.SSE().ServeHTTP(recorder, request)
		close(done)
	}()

	var body string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, body, _ = recorder.snapshot()
		if strings.Contains(body, "event: endpoint") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE handler did not stop after the request context ended")
	}

	status, body, header := recorder.snapshot()
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if contentType := header.Get("Content-Type"); contentType != "text/event-stream" {
		t.Fatalf("content type = %q, want text/event-stream", contentType)
	}
	if !strings.Contains(body, "event: endpoint") || !strings.Contains(body, "sessionid=") {
		t.Fatalf("body = %q, want an endpoint event with a session id", body)
	}
}

// A Runtime Token initializes an SSE session and the JSON-RPC response arrives
// on the same stream.
func TestMCPSSEInitializesWithRuntimeToken(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), workspace.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	result := initializeOverSSE(t, client, plain)
	var initialized struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(result, &initialized); err != nil {
		t.Fatalf("decode initialize result %s: %v", result, err)
	}
	if initialized.ProtocolVersion == "" || initialized.ServerInfo.Name != "owl-connect" {
		t.Fatalf("initialize result = %s, want a protocol version and owl-connect server info", result)
	}
}

// BDD triggers-files-mcp.feature scenarios 6
//
// A tools/call on an initialized SSE session runs with the session's Runtime
// Token.
func TestMCPSSEToolsCallUsesRuntimeToken(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), workspace.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	handler := mcp.SSE()
	recorder, cancel := connectSSE(t, client, handler, plain)
	defer cancel()
	endpoint := sseEventEndpoint(t, recorder)
	if status := postSSE(t, handler, endpoint, initializeRequest, plain); status != http.StatusAccepted {
		t.Fatalf("initialize POST status = %d, want 202", status)
	}
	waitForSSEEvent(t, recorder, "message")

	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_actions","arguments":{"query":"echo"}}}`
	if status := postSSE(t, handler, endpoint, call, plain); status != http.StatusAccepted {
		t.Fatalf("tools/call POST status = %d, want 202", status)
	}
	result, rpcError := waitForRPC(t, recorder, 2)
	if len(rpcError) > 0 && string(rpcError) != "null" {
		t.Fatalf("tools/call error = %s", rpcError)
	}
	if !strings.Contains(string(result), "example.echo") {
		t.Fatalf("tools/call result = %s, want the catalog actions", result)
	}
}

// An invalid Runtime Token rejects the tool call before the runtime executes
// anything.
func TestMCPSSEToolsCallRejectsInvalidToken(t *testing.T) {
	client := tests.New(t)
	handler := mcp.SSE()
	recorder, cancel := connectSSE(t, client, handler, "owl_invalid")
	defer cancel()
	endpoint := sseEventEndpoint(t, recorder)
	if status := postSSE(t, handler, endpoint, initializeRequest, "owl_invalid"); status != http.StatusAccepted {
		t.Fatalf("initialize POST status = %d, want 202", status)
	}
	waitForSSEEvent(t, recorder, "message")

	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"execute_action","arguments":{"actionId":"example.echo","input":{"hello":"world"}}}}`
	if status := postSSE(t, handler, endpoint, call, "owl_invalid"); status != http.StatusAccepted {
		t.Fatalf("tools/call POST status = %d, want 202", status)
	}
	result, _ := waitForRPC(t, recorder, 2)
	if !strings.Contains(string(result), "Runtime Token") {
		t.Fatalf("tools/call result = %s, want a Runtime Token error", result)
	}
	runs, err := model.Query[models.Run]().Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 0 {
		t.Fatalf("runs = %d, want none for a rejected token", len(runs))
	}
}

// BDD runtime-access.feature scenarios 8
func TestMCPSSEReloadsStoredTokenGrants(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), workspace.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = workspace.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	handler := mcp.SSE()
	recorder, cancel := connectSSE(t, client, handler, plain)
	defer cancel()
	endpoint := sseEventEndpoint(t, recorder)
	if status := postSSE(t, handler, endpoint, initializeRequest, plain); status != http.StatusAccepted {
		t.Fatalf("initialize POST status = %d, want 202", status)
	}
	waitForSSEEvent(t, recorder, "message")

	if _, err := runtime.UpdateTokenGrants(client.Context(), workspace.ID, tokenID(t, client, plain), runtime.TokenGrantInput{
		AllowedActions: []string{"example.*"},
		BlockedActions: []string{"example.echo"},
	}); err != nil {
		t.Fatalf("update grants: %v", err)
	}

	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"execute_action","arguments":{"actionId":"example.echo","input":{"hello":"world"}}}}`
	if status := postSSE(t, handler, endpoint, call, plain); status != http.StatusAccepted {
		t.Fatalf("tools/call POST status = %d, want 202", status)
	}
	result, rpcError := waitForRPC(t, recorder, 2)
	if !strings.Contains(string(result)+string(rpcError), "policy_denied") {
		t.Fatalf("tools/call result = %s error = %s, want policy_denied", result, rpcError)
	}
	runs, err := model.Query[models.Run]().WhereEq("workspace_id", workspace.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 0 {
		t.Fatalf("runs = %d, want none for a blocked action", len(runs))
	}
}

// Without a valid Runtime Token, initialize over SSE answers exactly like the
// streamable HTTP transport: initialize is unauthenticated, tool calls are not.
func TestMCPSSEInitializeWithoutValidTokenMatchesStreamableHTTP(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		token string
	}{
		{name: "missing token"},
		{name: "invalid token", token: "owl_invalid"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			client := tests.New(t)

			overSSE := initializeOverSSE(t, client, testCase.token)
			overHTTP := initializeOverStreamableHTTP(t, client, testCase.token)
			if !bytes.Equal(overSSE, overHTTP) {
				t.Fatalf("SSE result = %s, streamable HTTP result = %s, want the same", overSSE, overHTTP)
			}
		})
	}
}
