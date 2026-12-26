package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const timemSpaceBaseURL = "https://api.space.timem.cloud"

type timemSpaceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTimemSpaceExecutor() *timemSpaceExecutor {
	return &timemSpaceExecutor{client: http.DefaultClient, baseURL: timemSpaceBaseURL}
}

var timemSpaceTools = map[string]bool{
	"timem_space.list_tools": true, "timem_space.call_tool": true,
	"timem_space.classify_memory_scene": true, "timem_space.create_memory": true,
	"timem_space.delete_memory": true, "timem_space.ready": true,
	"timem_space.search_memories": true,
}

func (e *timemSpaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !timemSpaceTools[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TiMEM Space", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := "tools/call"
	var params map[string]any
	if req.ActionID == "timem_space.list_tools" {
		method = "tools/list"
		params = map[string]any{}
	} else if req.ActionID == "timem_space.call_tool" {
		toolName, err := providers.ProviderInputString(input, "toolName")
		if err != nil {
			return nil, err
		}
		arguments, _, err := providers.ProviderOptionalObject(input, "arguments")
		if err != nil {
			return nil, err
		}
		if arguments == nil {
			arguments = map[string]any{}
		}
		params = map[string]any{"name": toolName, "arguments": arguments}
	} else {
		toolName, ok := strings.CutPrefix(req.ActionID, "timem_space.")
		if !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		params = map[string]any{"name": toolName, "arguments": input}
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "TiMEM Space", auth, secret, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + "/mcp/",
		Body: map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  method,
			"params":  params,
		},
		Headers: map[string]string{"accept": "application/json, text/event-stream"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TiMEM Space MCP response must be an object.")
	}
	if rpcError, ok := record["error"].(map[string]any); ok {
		message := providers.ProviderErrorMessage(rpcError)
		if message == "" {
			message = "TiMEM Space MCP request failed."
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), secret)
	}
	result, ok := record["result"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TiMEM Space MCP result is missing.")
	}
	if result["isError"] == true {
		message := timemSpaceTextContent(result["content"])
		if message == "" {
			message = "TiMEM Space MCP tool failed."
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), secret)
	}
	if method == "tools/list" {
		tools, _ := result["tools"].([]any)
		if tools == nil {
			tools = []any{}
		}
		return map[string]any{"tools": tools}, nil
	}
	if structured, ok := result["structuredContent"]; ok {
		return map[string]any{"result": structured}, nil
	}
	text := timemSpaceTextContent(result["content"])
	if text == "" {
		return map[string]any{"result": result}, nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err == nil {
		return map[string]any{"result": parsed}, nil
	}

	return map[string]any{"result": text}, nil
}

func timemSpaceTextContent(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok || record["type"] != "text" {
			continue
		}
		if text, ok := record["text"].(string); ok && strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}

	return strings.Join(parts, "\n")
}
