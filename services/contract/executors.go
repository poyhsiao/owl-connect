package contract

import (
	"context"

	"app/models"
)

// Provider is one entry in the runtime catalog. Only providers registered in
// DefaultCatalog appear in any public interface; unmigrated providers are
// indistinguishable from nonexistent ones (ADR-0001).
type Provider struct {
	Service         string                      `json:"service"`
	DisplayName     string                      `json:"displayName"`
	Description     string                      `json:"description,omitempty"`
	AuthTypes       []models.ConnectionAuthType `json:"authTypes"`
	OAuth2          *OAuth2AuthDefinition       `json:"oauth2,omitempty"`
	Actions         []ActionDefinition          `json:"actions,omitempty"`
	Triggers        []TriggerDefinition         `json:"triggers,omitempty"`
	Executor        Executor                    `json:"-"`
	TriggerExecutor TriggerExecutor             `json:"-"`
	Proxy           ProxyExecutor               `json:"-"`
}

// ActionDefinition describes one executable action of a provider.
type ActionDefinition struct {
	ID             string         `json:"id"`
	Service        string         `json:"service"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	OperationType  string         `json:"operationType,omitempty"`
	RequiredScopes []string       `json:"requiredScopes,omitempty"`
	InputSchema    map[string]any `json:"inputSchema,omitempty"`
	OutputSchema   map[string]any `json:"outputSchema,omitempty"`
}

// TriggerDefinition describes one trigger exposed by a provider.
type TriggerDefinition struct {
	ID          string                    `json:"id"`
	Service     string                    `json:"service"`
	Name        string                    `json:"name"`
	Description string                    `json:"description,omitempty"`
	Operations  []models.TriggerOperation `json:"operations"`
}

// TriggerExecutor runs one trigger operation.
type TriggerExecutor interface {
	Execute(ctx context.Context, req TriggerExecuteRequest) (any, error)
}

// TriggerExecuteRequest is the input handed to a provider trigger executor.
type TriggerExecuteRequest struct {
	TriggerID      string
	Operation      models.TriggerOperation
	Input          map[string]any
	Credentials    string
	ConnectionName string
}

// Executor runs one action. Credentials is the decrypted credential payload
// of the resolved connection (empty for no_auth).
type Executor interface {
	Execute(ctx context.Context, req ExecuteRequest) (any, error)
}

// ExecuteRequest is the input handed to a provider executor.
type ExecuteRequest struct {
	ActionID    string
	Input       map[string]any
	Credentials string
	// ConnectionName is the resolved connection name ("default" when unnamed).
	ConnectionName string
	// Token is the runtime token that authorized the action. File-producing
	// actions use it to scope transit files to the workspace.
	Token *models.RuntimeToken
}

// ProxyExecutor forwards a request to the provider's API.
type ProxyExecutor interface {
	Proxy(ctx context.Context, req ProxyRequest) (*ProxyResponse, error)
}

// ProxyFile is a transit file handed to a proxy executor as execution input.
type ProxyFile struct {
	ID       int64
	Name     string
	MimeType string
	Body     []byte
}

// ProxyRequest describes one proxied call.
type ProxyRequest struct {
	Service     string
	Method      string
	Path        string
	Query       map[string][]string
	Headers     map[string][]string
	Body        []byte
	ContentType string
	Credentials string
	File        *ProxyFile
}

// ProxyResponse is the upstream reply, returned verbatim to the caller.
type ProxyResponse struct {
	Status      int
	ContentType string
	Body        []byte
}
