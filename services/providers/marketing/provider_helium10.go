package marketing

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const helium10MCPEndpoint = "https://mcp.helium10.com/mcp"

type Helium10Executor struct {
	client   *http.Client
	endpoint string
}

func NewHelium10Executor() *Helium10Executor {
	return &Helium10Executor{client: http.DefaultClient, endpoint: helium10MCPEndpoint}
}

var helium10Actions = map[string]providers.OAuth2MCPAction{
	"helium10.list_tools": {ListTools: true},
	"helium10.call_tool":  {Required: []string{"toolName"}},
}

func (e *Helium10Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if _, ok := helium10Actions[req.ActionID]; !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	config := providers.OAuth2MCPConfig{Label: "Helium 10", Endpoint: e.endpoint}
	if req.ActionID == "helium10.call_tool" {
		if _, err := providers.ProviderInputString(req.Input, "toolName"); err != nil {
			return nil, err
		}
		arguments := map[string]any{}
		if raw, exists := req.Input["arguments"]; exists && raw != nil {
			record, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
		name, _ := providers.ProviderInputString(req.Input, "toolName")
		return providers.OAuth2MCPExecute(ctx, e.client, config, req.Credentials, func(session *mcp.ClientSession) (any, error) {
			return providers.OAuth2MCPCallTool(ctx, session, config.Label, name, arguments)
		})
	}

	return providers.OAuth2MCPExecuteAction(ctx, e.client, config, req.Credentials, req.ActionID, helium10Actions, req.Input)
}
