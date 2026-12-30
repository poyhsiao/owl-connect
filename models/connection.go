package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/model"
)

// ConnectionAuthType mirrors the original provider auth taxonomy.
type ConnectionAuthType string

const (
	AuthNoAuth           ConnectionAuthType = "no_auth"
	AuthAPIKey           ConnectionAuthType = "api_key"
	AuthCustomCredential ConnectionAuthType = "custom_credential"
	AuthOAuth2           ConnectionAuthType = "oauth2"
	// AuthMarketplace is the synthesized virtual connection type backed by the
	// configured Marketplace snapshot; it is never stored in connections.
	AuthMarketplace ConnectionAuthType = "marketplace"
)

type ConnectionStatus string

const (
	ConnectionActive         ConnectionStatus = "active"
	ConnectionDisabled       ConnectionStatus = "disabled"
	ConnectionRetired        ConnectionStatus = "retired"
	ConnectionReauthRequired ConnectionStatus = "reauth_required"
)

// ConnectionSource says who holds the provider credential: the Workspace
// (self-hosted) or a managed project (SaaS). The stored values stay "local"
// and "saas" to match the reference schema.
type ConnectionSource string

const (
	ConnectionSourceSelfHosted ConnectionSource = "local"
	ConnectionSourceSaas       ConnectionSource = "saas"
)

// Connection is a workspace-owned provider credential (ADR-0005/0006).
// Credentials stores the encrypted credential JSON (or raw credential text);
// it is never serialized and never stored as plaintext.
type Connection struct {
	model.Model

	ID                int64                    `json:"id"`
	WorkspaceID       int64                    `json:"workspace_id"`
	Provider          string                   `json:"provider"`
	Name              string                   `json:"name"`
	AuthType          ConnectionAuthType       `json:"auth_type"`
	Credentials       *crypt.Encrypted[string] `json:"-" db:"credentials"`
	Status            ConnectionStatus         `json:"status" db:"status,default"`
	Revision          int64                    `json:"revision" db:"revision,default"`
	Source            ConnectionSource         `json:"source" db:"source,default"`
	ManagedProjectID  *string                  `json:"managed_project_id,omitempty"`
	ProviderConfigID  *string                  `json:"provider_config_id,omitempty"`
	ExternalUserID    *string                  `json:"external_user_id,omitempty"`
	RemoteAccountID   *string                  `json:"remote_account_id,omitempty"`
	LocalRequestID    *string                  `json:"local_request_id,omitempty"`
	ProviderAccountID *string                  `json:"provider_account_id,omitempty"`
	Metadata          *string                  `json:"metadata,omitempty"`
	CreatedAt         time.Time                `json:"created_at"`
	UpdatedAt         time.Time                `json:"updated_at"`
}

// CredentialJSON returns the decrypted credential payload, or "" when unset.
func (c *Connection) CredentialJSON() string {
	if c == nil || c.Credentials == nil {
		return ""
	}
	return c.Credentials.Value
}

// SetCredentials encrypts the credential payload for storage.
func (c *Connection) SetCredentials(plain string) {
	enc := crypt.NewEncrypted(plain)
	c.Credentials = &enc
}

// UsesHostedCredentials reports whether a managed project holds the provider
// credential instead of this deployment (ADR-0012). A connection without a
// managed project is always self-hosted.
func (c *Connection) UsesHostedCredentials() bool {
	return c != nil && c.Source == ConnectionSourceSaas && c.ManagedProjectID != nil
}

// ForWorkspace scopes connections to a workspace.
func ConnectionForWorkspace(workspaceID int64) func(q *model.Builder[Connection]) *model.Builder[Connection] {
	return func(q *model.Builder[Connection]) *model.Builder[Connection] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
