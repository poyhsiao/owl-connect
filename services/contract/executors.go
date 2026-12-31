package contract

import (
	"context"
	"time"

	"app/models"
)

// Provider is one entry in the runtime catalog. Only providers registered in
// DefaultCatalog appear in any public interface; unmigrated providers are
// indistinguishable from nonexistent ones (ADR-0001).
type Provider struct {
	Service            string                      `json:"service"`
	DisplayName        string                      `json:"displayName"`
	Description        string                      `json:"description,omitempty"`
	Categories         []string                    `json:"categories,omitempty"`
	AuthTypes          []models.ConnectionAuthType `json:"authTypes"`
	Auth               []AuthSetup                 `json:"auth,omitempty"`
	HomepageURL        string                      `json:"homepageUrl,omitempty"`
	IconURL            string                      `json:"iconUrl,omitempty"`
	OAuth2             *OAuth2AuthDefinition       `json:"oauth2,omitempty"`
	Actions            []ActionDefinition          `json:"actions,omitempty"`
	Triggers           []TriggerDefinition         `json:"triggers,omitempty"`
	TriggerPermissions []TriggerPermission         `json:"triggerPermissions,omitempty"`
	Executor           Executor                    `json:"-"`
	TriggerExecutor    TriggerExecutor             `json:"-"`
	Proxy              ProxyExecutor               `json:"-"`
}

// AuthSetup describes one credential mode accepted by a provider, without
// protocol details or stored credentials.
type AuthSetup struct {
	Type          models.ConnectionAuthType `json:"type"`
	Label         string                    `json:"label,omitempty"`
	Description   string                    `json:"description,omitempty"`
	Fields        []AuthField               `json:"fields,omitempty"`
	ClientFields  []AuthField               `json:"clientFields,omitempty"`
	ClientSetup   *OAuthClientSetup         `json:"clientSetup,omitempty"`
	Scopes        []string                  `json:"scopes,omitempty"`
	OptionalScope []string                  `json:"optionalScopes,omitempty"`
}

// AuthField describes one form input of an auth mode.
type AuthField struct {
	Key          string `json:"key"`
	Label        string `json:"label,omitempty"`
	InputType    string `json:"inputType,omitempty"`
	Required     bool   `json:"required,omitempty"`
	Secret       bool   `json:"secret,omitempty"`
	Placeholder  string `json:"placeholder,omitempty"`
	Description  string `json:"description,omitempty"`
	Location     string `json:"location,omitempty"`
	DefaultValue string `json:"defaultValue,omitempty"`
}

// ActionDefinition describes one executable action of a provider.
type ActionDefinition struct {
	ID                  string          `json:"id"`
	Service             string          `json:"service"`
	Name                string          `json:"name"`
	Description         string          `json:"description,omitempty"`
	OperationType       string          `json:"operationType,omitempty"`
	RequiredScopes      []string        `json:"requiredScopes,omitempty"`
	ProviderPermissions []string        `json:"providerPermissions"`
	InputSchema         map[string]any  `json:"inputSchema,omitempty"`
	OutputSchema        map[string]any  `json:"outputSchema,omitempty"`
	FollowUpActions     []string        `json:"followUpActions,omitempty"`
	AsyncLifecycle      *AsyncLifecycle `json:"asyncLifecycle,omitempty"`
}

// AsyncLifecycle links the start and status actions of an async provider flow.
type AsyncLifecycle struct {
	StartActionID  string `json:"startActionId"`
	StatusActionID string `json:"statusActionId"`
	CancelActionID string `json:"cancelActionId,omitempty"`
}

// TriggerDefinition describes one trigger exposed by a provider.
type TriggerDefinition struct {
	ID                string                    `json:"id"`
	Service           string                    `json:"service"`
	Key               string                    `json:"key,omitempty"`
	Provider          string                    `json:"provider,omitempty"`
	Name              string                    `json:"name"`
	DisplayName       string                    `json:"displayName,omitempty"`
	Description       string                    `json:"description,omitempty"`
	Type              string                    `json:"type,omitempty"`
	DefinitionVersion int                       `json:"definitionVersion,omitempty"`
	Operations        []models.TriggerOperation `json:"operations"`
	ConfigInputs      []map[string]any          `json:"configInputs,omitempty"`
	Outputs           []map[string]any          `json:"outputs,omitempty"`
	Endpoint          map[string]any            `json:"endpoint,omitempty"`
}

// TriggerPermission describes the provider-native permission guidance for a
// trigger. RequiredScopes mirrors ProviderPermissions on the runtime wire.
type TriggerPermission struct {
	ID                        string   `json:"id"`
	Name                      string   `json:"name"`
	Description               string   `json:"description"`
	ProviderPermissions       []string `json:"providerPermissions"`
	RequiredScopes            []string `json:"requiredScopes"`
	ProviderScopeAlternatives []string `json:"providerScopeAlternatives,omitempty"`
	Instructions              string   `json:"instructions,omitempty"`
}

// TriggerExecutor runs one trigger operation.
type TriggerExecutor interface {
	Execute(ctx context.Context, req TriggerExecuteRequest) (any, error)
}

// TriggerIDSupport is an optional TriggerExecutor interface listing the
// trigger ids the executor implements; the catalog publishes only those
// triggers (and their permissions) for the provider.
type TriggerIDSupport interface {
	SupportedTriggerIDs() []string
}

// TriggerExecuteRequest is the input handed to a provider trigger executor.
type TriggerExecuteRequest struct {
	TriggerID          string
	Operation          models.TriggerOperation
	Input              map[string]any
	Credentials        string
	ConnectionName     string
	ProviderAccountID  string
	AuthType           models.ConnectionAuthType
	ConnectionID       int64
	ConnectionRevision int64
	WorkspaceID        int64
	RuntimeTokenID     int64
	Now                time.Time
	State              *TriggerState
}

// TriggerState lets a provider executor persist checkpoint and remote
// subscription state during stateful operations.
type TriggerState struct {
	Checkpoint       any
	Subscription     map[string]any
	SaveCheckpoint   func(any) error
	SaveSubscription func(map[string]any, time.Time) error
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
