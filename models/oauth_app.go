package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// OAuthApp is a workspace-provided OAuth client credential (ADR-0005).
type OAuthApp struct {
	model.Model

	ID           int64                    `json:"id"`
	WorkspaceID  int64                    `json:"workspace_id"`
	Provider     string                   `json:"provider"`
	Name         string                   `json:"name"`
	ClientID     string                   `json:"client_id"`
	ClientSecret *crypt.Encrypted[string] `json:"-" db:"client_secret"`
	Scopes       db.JSON[[]string]        `json:"scopes,omitempty"`
	RedirectURIs db.JSON[[]string]        `json:"redirect_uris,omitempty"`
	CreatedAt    time.Time                `json:"created_at"`
	UpdatedAt    time.Time                `json:"updated_at"`
}

// TableName overrides the default o_auth_apps derivation.
func (OAuthApp) TableName() string { return "oauth_apps" }

func (o *OAuthApp) SecretValue() string {
	if o.ClientSecret == nil {
		return ""
	}
	return o.ClientSecret.Value
}

func (o *OAuthApp) SetSecret(plain string) {
	v := crypt.NewEncrypted(plain)
	o.ClientSecret = &v
}

// OAuthAppForWorkspace scopes OAuth apps to a workspace.
func OAuthAppForWorkspace(workspaceID int64) func(q *model.Builder[OAuthApp]) *model.Builder[OAuthApp] {
	return func(q *model.Builder[OAuthApp]) *model.Builder[OAuthApp] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
