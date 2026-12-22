package mcp

import (
	"context"
	"errors"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"app/models"
	"app/services/catalog"
	"app/services/contract"
	"app/services/runtime"
)

const mcpImplementationVersion = "0.1.0"

var mcpSchemaCache = sdkmcp.NewSchemaCache()

// MCPExecuteActionInput is the argument schema of the execute_action tool.
type MCPExecuteActionInput struct {
	ActionID   string         `json:"actionId"`
	Connection string         `json:"connection,omitempty"`
	Input      map[string]any `json:"input,omitempty"`
}

// MCPDescribeActionInput is the argument schema of the describe_action tool.
type MCPDescribeActionInput struct {
	ActionID string `json:"actionId"`
}

type mcpNoInput struct{}

// MCPActionSummary is one ready action listed by list_actions.
type MCPActionSummary struct {
	ID             string   `json:"id"`
	Service        string   `json:"service"`
	Name           string   `json:"name"`
	Description    string   `json:"description,omitempty"`
	OperationType  string   `json:"operationType,omitempty"`
	RequiredScopes []string `json:"requiredScopes,omitempty"`
}

// MCPExecuteActionOutput is the result of an execute_action call.
type MCPExecuteActionOutput struct {
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
}

// NewMCPServer builds the tool set for one authenticated runtime token.
// A nil token still yields a server, but every tool call fails closed.
func NewMCPServer(rt *runtime.Runtime, cat *catalog.Catalog, token *models.RuntimeToken) *sdkmcp.Server {
	s := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "owl-connect", Version: mcpImplementationVersion}, &sdkmcp.ServerOptions{SchemaCache: mcpSchemaCache})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "list_actions",
		Description: "List actions from ready providers in the runtime catalog.",
	}, func(_ context.Context, _ *sdkmcp.CallToolRequest, _ mcpNoInput) (*sdkmcp.CallToolResult, []MCPActionSummary, error) {
		if token == nil {
			return nil, nil, mcpTokenError()
		}

		var out []MCPActionSummary
		for _, p := range cat.Providers() {
			if p.Executor == nil {
				continue
			}
			for _, a := range p.Actions {
				out = append(out, MCPActionSummary{
					ID:             a.ID,
					Service:        a.Service,
					Name:           a.Name,
					Description:    a.Description,
					OperationType:  a.OperationType,
					RequiredScopes: a.RequiredScopes,
				})
			}
		}

		return nil, out, nil
	})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "describe_action",
		Description: "Describe one action, including its input and output schemas.",
	}, func(_ context.Context, _ *sdkmcp.CallToolRequest, in MCPDescribeActionInput) (*sdkmcp.CallToolResult, contract.ActionDefinition, error) {
		if token == nil {
			return nil, contract.ActionDefinition{}, mcpTokenError()
		}

		a, p, ok := cat.Action(in.ActionID)
		if !ok || p == nil || p.Executor == nil {
			return nil, contract.ActionDefinition{}, contract.Errorf(contract.ErrActionNotFound, "Action %q not found.", in.ActionID)
		}

		return nil, a, nil
	})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "execute_action",
		Description: "Execute one catalog action in the token's workspace.",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in MCPExecuteActionInput) (*sdkmcp.CallToolResult, MCPExecuteActionOutput, error) {
		if token == nil {
			return nil, MCPExecuteActionOutput{}, mcpTokenError()
		}

		res, err := rt.ExecuteAction(ctx, token, runtime.ExecuteActionInput{
			ActionID:       in.ActionID,
			ConnectionName: in.Connection,
			Input:          in.Input,
			Caller:         models.CallerMCP,
		})
		if err != nil {
			return nil, MCPExecuteActionOutput{}, err
		}

		return nil, MCPExecuteActionOutput{Status: res.Status, Body: res.Body}, nil
	})

	return s
}

func mcpTokenError() error {
	return errors.New("MCP tool calls require a valid Runtime Token.")
}
