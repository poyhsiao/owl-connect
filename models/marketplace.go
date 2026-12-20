package models

import (
	"time"

	"go.laravel.com/db"
)

// MarketplaceSetting is the platform-wide marketplace configuration. It is not
// workspace-owned, so it carries no workspace_id (ADR-0006 scope).
type MarketplaceSetting struct {
	ID           int64             `json:"id"`
	DiscoveryURL *string           `json:"discovery_url,omitempty"`
	APIKey       *string           `json:"api_key,omitempty"`
	Enabled      bool              `json:"enabled"`
	Providers    db.JSON[[]string] `json:"providers,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

func (MarketplaceSetting) TableName() string { return "marketplace_config" }

type ProviderPreference struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspace_id"`
	Service     string    `json:"service"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
