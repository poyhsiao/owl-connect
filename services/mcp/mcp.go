package mcp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/catalog"
	"app/services/contract"
	"app/services/runtime"
)

const mcpImplementationVersion = "0.1.0"

var mcpSchemaCache = sdkmcp.NewSchemaCache()

// ToolSummary is the public projection served by GET /mcp/tools.
type ToolSummary struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// ToolSummaries returns the MCP tool discovery list in stable order.
func ToolSummaries() []ToolSummary {
	return []ToolSummary{
		{Name: "list_apps", Title: "List Apps", Description: "List ready providers and their policy-allowed connections."},
		{Name: "list_connections", Title: "List Connections", Description: "List policy-allowed connections in the token's workspace."},
		{Name: "search_actions", Title: "Search Actions", Description: "Search catalog actions with policy capability and input summary."},
		{Name: "get_action_guide", Title: "Get Action Guide", Description: "Describe one action, its schemas, policy and markdown guide."},
		{Name: "execute_action", Title: "Execute Action", Description: "Execute one catalog action in the token's workspace."},
	}
}

type listAppsInput struct {
	Query string `json:"query,omitempty"`
}

type listConnectionsInput struct {
	Service string `json:"service,omitempty"`
}

type searchActionsInput struct {
	Query   string `json:"query,omitempty"`
	Service string `json:"service,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type getActionGuideInput struct {
	ActionID       string `json:"actionId"`
	ConnectionName string `json:"connectionName,omitempty"`
}

// ExecuteActionInput is the argument schema of the execute_action tool.
type ExecuteActionInput struct {
	ActionID       string         `json:"actionId"`
	Connection     string         `json:"connection,omitempty"`
	ConnectionName string         `json:"connectionName,omitempty"`
	Input          map[string]any `json:"input,omitempty"`
}

type mcpNoInput struct{}

// AppSummary is one ready provider listed by list_apps.
type AppSummary struct {
	Service               string                      `json:"service"`
	DisplayName           string                      `json:"displayName"`
	Categories            []string                    `json:"categories,omitempty"`
	AuthTypes             []models.ConnectionAuthType `json:"authTypes,omitempty"`
	ActionCount           int                         `json:"actionCount"`
	ExecutableActionCount int                         `json:"executableActionCount"`
	Connection            *ConnectionSummary          `json:"connection,omitempty"`
}

// ConnectionSummary is a credential-free connection view.
type ConnectionSummary struct {
	ID             string                    `json:"id"`
	Service        string                    `json:"service"`
	ConnectionName string                    `json:"connectionName"`
	AuthType       models.ConnectionAuthType `json:"authType"`
	Default        bool                      `json:"default"`
	Virtual        bool                      `json:"virtual,omitempty"`
}

type mcpPolicyView struct {
	Allowed bool   `json:"allowed"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type mcpInputField struct {
	Name        string `json:"name"`
	Required    bool   `json:"required"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
}

// ActionSearchResult is one action returned by search_actions.
type ActionSearchResult struct {
	ID            string `json:"id"`
	Service       string `json:"service"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	OperationType string `json:"operationType,omitempty"`
	Capability    struct {
		Execution struct {
			LocallyExecutable bool `json:"locallyExecutable"`
			NeedsCredential   bool `json:"needsCredential"`
		} `json:"execution"`
		Policy mcpPolicyView `json:"policy"`
	} `json:"capability"`
	InputSummary []mcpInputField `json:"inputSummary"`
}

// ActionGuideOutput is the result of get_action_guide.
type ActionGuideOutput struct {
	Action   contract.ActionDefinition `json:"action"`
	Policy   mcpPolicyView             `json:"policy"`
	Markdown string                    `json:"markdown"`
}

// ExecuteActionOutput is the result of an execute_action call.
type ExecuteActionOutput struct {
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
}

// NewMCPServer builds the five reference-aligned MCP tools for one token.
// A nil token still yields a server, but every tool call fails closed.
func NewMCPServer(rt *runtime.Runtime, cat *catalog.Catalog, token *models.RuntimeToken) *sdkmcp.Server {
	summaries := ToolSummaries()
	s := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "owl-connect", Version: mcpImplementationVersion}, &sdkmcp.ServerOptions{SchemaCache: mcpSchemaCache})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "list_apps",
		Title:       "List Apps",
		Description: summaries[0].Description,
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in listAppsInput) (*sdkmcp.CallToolResult, []AppSummary, error) {
		tok, err := activeToken(ctx, token)
		if err != nil {
			return nil, nil, err
		}
		scope, err := runtime.ScopeFor(ctx, tok)
		if err != nil {
			return nil, nil, err
		}
		connections, err := workspaceConnections(ctx, tok.WorkspaceID)
		if err != nil {
			return nil, nil, err
		}
		allowed := allowedConnections(connections, scope)
		byService := make(map[string]*ConnectionSummary)
		for _, c := range allowed {
			if c.Status != models.ConnectionActive {
				continue
			}
			summary := connectionSummary(c)
			if c.Name == "default" || byService[c.Provider] == nil {
				byService[c.Provider] = &summary
			}
		}
		stored := storedServices(connections)
		for _, p := range cat.Providers() {
			if stored[p.Service] || byService[p.Service] != nil || !hasNoAuth(p) {
				continue
			}
			summary := virtualNoAuthSummary(p.Service, "default")
			byService[p.Service] = &summary
		}

		query := strings.ToLower(strings.TrimSpace(in.Query))
		out := make([]AppSummary, 0)
		for _, p := range cat.Providers() {
			if p.Executor == nil {
				continue
			}
			if query != "" && !appMatches(p, query) {
				continue
			}
			app := AppSummary{
				Service:     p.Service,
				DisplayName: p.DisplayName,
				Categories:  p.Categories,
				AuthTypes:   p.AuthTypes,
				ActionCount: len(p.Actions),
				Connection:  byService[p.Service],
			}
			for _, a := range p.Actions {
				if scope.CheckAction(a.ID) == nil {
					app.ExecutableActionCount++
				}
			}
			out = append(out, app)
		}

		return nil, out, nil
	})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "list_connections",
		Title:       "List Connections",
		Description: summaries[1].Description,
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in listConnectionsInput) (*sdkmcp.CallToolResult, []ConnectionSummary, error) {
		tok, err := activeToken(ctx, token)
		if err != nil {
			return nil, nil, err
		}
		scope, err := runtime.ScopeFor(ctx, tok)
		if err != nil {
			return nil, nil, err
		}
		connections, err := workspaceConnections(ctx, tok.WorkspaceID)
		if err != nil {
			return nil, nil, err
		}
		out := make([]ConnectionSummary, 0)
		for _, c := range allowedConnections(connections, scope) {
			if in.Service != "" && c.Provider != in.Service {
				continue
			}
			out = append(out, connectionSummary(c))
		}
		stored := storedServices(connections)
		for _, p := range cat.Providers() {
			if stored[p.Service] || !hasNoAuth(p) || (in.Service != "" && p.Service != in.Service) {
				continue
			}
			out = append(out, virtualNoAuthSummary(p.Service, "default"))
		}

		return nil, out, nil
	})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "search_actions",
		Title:       "Search Actions",
		Description: summaries[2].Description,
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in searchActionsInput) (*sdkmcp.CallToolResult, []ActionSearchResult, error) {
		tok, err := activeToken(ctx, token)
		if err != nil {
			return nil, nil, err
		}
		scope, err := runtime.ScopeFor(ctx, tok)
		if err != nil {
			return nil, nil, err
		}
		limit := in.Limit
		if limit == 0 {
			limit = 10
		}
		if limit < 1 || limit > 50 {
			return nil, nil, fmt.Errorf("invalid_input: limit must be an integer between 1 and 50.")
		}
		found := cat.SearchActions(catalog.ActionSearchOptions{
			Query:   in.Query,
			Service: in.Service,
			Limit:   limit,
		})

		out := make([]ActionSearchResult, 0, len(found))
		for _, item := range found {
			action, provider, ok := cat.Action(item.ID)
			if !ok {
				continue
			}
			result := ActionSearchResult{
				ID:            action.ID,
				Service:       action.Service,
				Name:          action.Name,
				Description:   action.Description,
				OperationType: action.OperationType,
				InputSummary:  inputSummary(action.InputSchema),
			}
			result.Capability.Execution.LocallyExecutable = provider.Executor != nil
			result.Capability.Execution.NeedsCredential = !hasNoAuth(provider)
			result.Capability.Policy = policyView(scope.DecideAction(action.ID))
			out = append(out, result)
		}

		return nil, out, nil
	})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "get_action_guide",
		Title:       "Get Action Guide",
		Description: summaries[3].Description,
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in getActionGuideInput) (*sdkmcp.CallToolResult, ActionGuideOutput, error) {
		tok, err := activeToken(ctx, token)
		if err != nil {
			return nil, ActionGuideOutput{}, err
		}
		action, provider, ok := cat.Action(in.ActionID)
		if !ok {
			return nil, ActionGuideOutput{}, mcpError(contract.ErrActionNotFound)
		}
		scope, err := runtime.ScopeFor(ctx, tok)
		if err != nil {
			return nil, ActionGuideOutput{}, err
		}
		decision := scope.DecideAction(action.ID)
		if !decision.Allowed {
			return nil, ActionGuideOutput{}, fmt.Errorf("%s: %s", decision.Code, decision.Message)
		}
		if in.ConnectionName != "" {
			connDecision := scope.DecideConnection(in.ConnectionName)
			if !connDecision.Allowed {
				return nil, ActionGuideOutput{}, fmt.Errorf("%s: %s", connDecision.Code, connDecision.Message)
			}
		}

		return nil, ActionGuideOutput{
			Action:   action,
			Policy:   policyView(decision),
			Markdown: catalog.RenderActionMarkdown(action, provider),
		}, nil
	})

	sdkmcp.AddTool(s, &sdkmcp.Tool{
		Name:        "execute_action",
		Title:       "Execute Action",
		Description: summaries[4].Description,
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ExecuteActionInput) (*sdkmcp.CallToolResult, ExecuteActionOutput, error) {
		tok, err := activeToken(ctx, token)
		if err != nil {
			return nil, ExecuteActionOutput{}, err
		}
		scope, err := runtime.ScopeFor(ctx, tok)
		if err != nil {
			return nil, ExecuteActionOutput{}, err
		}
		if err := scope.CheckAction(in.ActionID); err != nil {
			return nil, ExecuteActionOutput{}, mcpError(err)
		}
		connection := in.Connection
		if connection == "" {
			connection = in.ConnectionName
		}
		if connection != "" && connection != "default" {
			if err := scope.CheckConnection(connection); err != nil {
				return nil, ExecuteActionOutput{}, mcpError(err)
			}
		}

		res, err := rt.ExecuteAction(ctx, tok, runtime.ExecuteActionInput{
			ActionID:       in.ActionID,
			ConnectionName: connection,
			Input:          in.Input,
			Caller:         models.CallerMCP,
		})
		if err != nil {
			return nil, ExecuteActionOutput{}, mcpError(err)
		}

		return nil, ExecuteActionOutput{Status: res.Status, Body: res.Body}, nil
	})

	return s
}

// activeToken reloads a persisted token's current grants for every call so
// long-lived MCP sessions observe revocation and policy edits. Synthetic JWT
// principals (ID 0) carry their verified expiry instead of a stored row.
func activeToken(ctx context.Context, token *models.RuntimeToken) (*models.RuntimeToken, error) {
	if token == nil {
		return nil, mcpTokenError()
	}
	if token.ID == 0 {
		if token.IsExpired() {
			return nil, mcpTokenError()
		}
		return token, nil
	}
	current, err := model.Query[models.RuntimeToken]().
		Scope(models.TokenForWorkspace(token.WorkspaceID)).
		WhereEq("id", token.ID).
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, mcpTokenError()
		}
		return nil, err
	}
	if current.IsRevoked() || current.IsExpired() {
		return nil, mcpTokenError()
	}

	return &current, nil
}

func mcpTokenError() error {
	return errors.New("MCP tool calls require a valid Runtime Token.")
}

func mcpError(err error) error {
	var re *contract.RuntimeError
	if errors.As(err, &re) && re.Code != "" {
		return fmt.Errorf("%s: %s", re.Code, re.Message)
	}

	return err
}

func policyView(decision contract.PolicyDecision) mcpPolicyView {
	return mcpPolicyView{Allowed: decision.Allowed, Code: decision.Code, Message: decision.Message}
}

func workspaceConnections(ctx context.Context, workspaceID int64) ([]models.Connection, error) {
	return model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(workspaceID)).OrderBy("id").Get(ctx)
}

func allowedConnections(rows []models.Connection, scope *runtime.Scope) []models.Connection {
	out := make([]models.Connection, 0, len(rows))
	for _, c := range rows {
		if c.AuthType == models.AuthNoAuth || scope.CheckConnection(c.Name) == nil {
			out = append(out, c)
		}
	}

	return out
}

func connectionSummary(c models.Connection) ConnectionSummary {
	return ConnectionSummary{
		ID:             strconv.FormatInt(c.ID, 10),
		Service:        c.Provider,
		ConnectionName: c.Name,
		AuthType:       c.AuthType,
		Default:        c.Name == "default",
	}
}

// virtualNoAuthSummary mirrors the reference `${service}:${connectionName}`
// virtual no_auth connection. It has no connections row.
func virtualNoAuthSummary(service, name string) ConnectionSummary {
	return ConnectionSummary{
		ID:             service + ":" + name,
		Service:        service,
		ConnectionName: name,
		AuthType:       models.AuthNoAuth,
		Default:        name == "default",
		Virtual:        true,
	}
}

// storedServices reports which provider services already have a stored
// connection; those providers never get a virtual no_auth entry.
func storedServices(rows []models.Connection) map[string]bool {
	out := make(map[string]bool, len(rows))
	for _, c := range rows {
		out[c.Provider] = true
	}

	return out
}

func appMatches(p *contract.Provider, query string) bool {
	fields := []string{p.Service, p.DisplayName, strings.Join(p.Categories, " ")}
	for _, t := range p.AuthTypes {
		fields = append(fields, string(t))
	}
	return strings.Contains(strings.ToLower(strings.Join(fields, " ")), query)
}

func hasNoAuth(p *contract.Provider) bool {
	for _, t := range p.AuthTypes {
		if t == models.AuthNoAuth {
			return true
		}
	}
	return false
}

func inputSummary(schema map[string]any) []mcpInputField {
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil
	}
	required := make(map[string]bool)
	if list, ok := schema["required"].([]any); ok {
		for _, item := range list {
			if name, ok := item.(string); ok {
				required[name] = true
			}
		}
	}
	out := make([]mcpInputField, 0, len(props))
	for name, raw := range props {
		field := mcpInputField{Name: name, Required: required[name]}
		if def, ok := raw.(map[string]any); ok {
			field.Type, _ = def["type"].(string)
			field.Description, _ = def["description"].(string)
		}
		out = append(out, field)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}
