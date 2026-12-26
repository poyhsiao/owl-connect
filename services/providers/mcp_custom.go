package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
)

// MCPToolProvider describes a custom-credential provider whose actions map
// onto streamable-HTTP MCP tools. For actions named "<service>.call_tool", the
// tool name comes from input["toolName"] instead of Actions.
type MCPToolProvider struct {
	Label            string
	Service          string
	DefaultEndpoint  string
	EndpointKey      string
	EndpointRequired bool
	TokenKey         string
	Actions          map[string]string
}

// MCPToolCredentials holds the parsed connection fields and values to redact.
type MCPToolCredentials struct {
	Endpoint string
	Headers  map[string]string
	Secrets  []string
}

// ParseMCPToolCredentials validates a custom_credential JSON object for an
// MCP-backed provider.
func (p MCPToolProvider) ParseMCPToolCredentials(credentials string) (*MCPToolCredentials, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s Connection credential must be a JSON object.", p.Label)
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	endpoint := values[p.EndpointKey]
	if endpoint == "" {
		endpoint = p.DefaultEndpoint
	}
	if endpoint == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s Connection credential needs %s.", p.Label, p.EndpointKey)
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s %s must be an absolute http or https URL.", p.Label, p.EndpointKey)
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	out := &MCPToolCredentials{Endpoint: parsed.String(), Headers: map[string]string{"accept": "application/json, text/event-stream"}}
	if p.EndpointRequired {
		out.Secrets = append(out.Secrets, endpoint)
	}
	if p.TokenKey != "" {
		token := values[p.TokenKey]
		if token == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s Connection credential needs %s.", p.Label, p.TokenKey)
		}
		out.Headers["authorization"] = "Bearer " + token
		out.Secrets = append(out.Secrets, token)
	}
	return out, nil
}

// Execute maps req.ActionID through p.Actions and invokes the MCP tool with
// input["arguments"] for call_tool actions or the action input for direct tools.
// The shape callback may transform the tool result; nil uses MCPToolResult.
func (p MCPToolProvider) Execute(ctx context.Context, req contract.ExecuteRequest, client *http.Client, endpointOverride string, shape func(tool string, result *mcp.CallToolResult) (any, error)) (any, error) {
	mapped, ok := p.Actions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	cred, err := p.ParseMCPToolCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	endpoint := cred.Endpoint
	if endpointOverride != "" {
		endpoint = strings.TrimRight(endpointOverride, "/")
	}
	tool := mapped
	arguments := map[string]any{}
	if req.ActionID == p.Service+".call_tool" {
		tool, err = ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		if value := req.Input["arguments"]; value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
	} else if req.Input != nil {
		arguments = req.Input
	}
	run := func(session *mcp.ClientSession) (any, error) {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, MCPToolError(p.Label, tool, result)
		}
		if shape != nil {
			return shape(tool, result)
		}
		return MCPToolResult(result), nil
	}
	out, err := MCPClient{
		Client:   client,
		Endpoint: endpoint,
		Headers:  cred.Headers,
		Label:    p.Label,
	}.WithSession(ctx, run)
	if err != nil {
		return nil, ProviderRedactAll(err, cred.Secrets...)
	}
	return out, nil
}

// ExecuteListTools handles a "list_tools" action against MCP tools/list.
func (p MCPToolProvider) ExecuteListTools(ctx context.Context, req contract.ExecuteRequest, client *http.Client, endpointOverride string) (any, error) {
	cred, err := p.ParseMCPToolCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	endpoint := cred.Endpoint
	if endpointOverride != "" {
		endpoint = strings.TrimRight(endpointOverride, "/")
	}
	run := func(session *mcp.ClientSession) (any, error) {
		result, err := session.ListTools(ctx, &mcp.ListToolsParams{})
		if err != nil {
			return nil, err
		}
		tools := make([]any, 0, len(result.Tools))
		for _, tool := range result.Tools {
			entry := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
			if tool.Description != "" {
				entry["description"] = tool.Description
			}
			if tool.Annotations != nil {
				entry["annotations"] = tool.Annotations
			}
			tools = append(tools, entry)
		}
		return map[string]any{"tools": tools}, nil
	}
	out, err := MCPClient{
		Client:   client,
		Endpoint: endpoint,
		Headers:  cred.Headers,
		Label:    p.Label,
	}.WithSession(ctx, run)
	if err != nil {
		return nil, ProviderRedactAll(err, cred.Secrets...)
	}
	return out, nil
}

// MCPToolResult normalizes structured or text MCP tool content.
func MCPToolResult(result *mcp.CallToolResult) any {
	if result.StructuredContent != nil {
		return map[string]any{"result": result.StructuredContent}
	}

	return map[string]any{"result": result}
}
