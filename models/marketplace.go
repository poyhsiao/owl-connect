package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// MarketplaceSetting is the platform-wide marketplace configuration. It is not
// workspace-owned, so it carries no workspace_id (ADR-0006 scope).
type MarketplaceSetting struct {
	ID           int64                    `json:"id"`
	DiscoveryURL *string                  `json:"discovery_url,omitempty"`
	APIKey       *crypt.Encrypted[string] `json:"-" db:"api_key"`
	Enabled      bool                     `json:"enabled"`
	Providers    db.JSON[[]string]        `json:"providers,omitempty"`
	CreatedAt    time.Time                `json:"created_at"`
	UpdatedAt    time.Time                `json:"updated_at"`
}

func (MarketplaceSetting) TableName() string { return "marketplace_config" }

// APIKeyValue returns the decrypted marketplace API key, or "" when unset.
func (m *MarketplaceSetting) APIKeyValue() string {
	if m == nil || m.APIKey == nil {
		return ""
	}

	return m.APIKey.Value
}

// SetAPIKey encrypts the marketplace API key for storage.
func (m *MarketplaceSetting) SetAPIKey(plain string) {
	key := crypt.NewEncrypted(plain)
	m.APIKey = &key
}

type ProviderPreference struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspace_id"`
	Service     string    `json:"service"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ProviderPreferenceForWorkspace scopes provider preferences to a workspace.
func ProviderPreferenceForWorkspace(workspaceID int64) func(q *model.Builder[ProviderPreference]) *model.Builder[ProviderPreference] {
	return func(q *model.Builder[ProviderPreference]) *model.Builder[ProviderPreference] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
