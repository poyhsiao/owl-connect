package models

import (
	"encoding/json"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// OAuthApp is a workspace-provided OAuth client credential (ADR-0005).
type OAuthApp struct {
	model.Model

	ID           int64                      `json:"id"`
	WorkspaceID  int64                      `json:"workspace_id"`
	Provider     string                     `json:"provider"`
	Name         string                     `json:"name"`
	ClientID     string                     `json:"client_id"`
	ClientSecret *crypt.Encrypted[string]   `json:"-" db:"client_secret"`
	Scopes       db.JSON[[]string]          `json:"scopes,omitempty"`
	RedirectURIs db.JSON[[]string]          `json:"redirect_uris,omitempty"`
	ExtraFields  db.JSON[map[string]string] `json:"extra_fields,omitempty"`
	SecretFields *crypt.Encrypted[string]   `json:"-" db:"secret_fields"`
	CreatedAt    time.Time                  `json:"created_at"`
	UpdatedAt    time.Time                  `json:"updated_at"`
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

// SecretFieldsValue returns the decrypted extra secret fields JSON, or "".
func (o *OAuthApp) SecretFieldsValue() string {
	if o.SecretFields == nil {
		return ""
	}
	return o.SecretFields.Value
}

// SecretFieldValues decodes the extra secret fields. A malformed payload is
// treated as no stored secrets so the next save can replace it.
func (o *OAuthApp) SecretFieldValues() map[string]string {
	values := map[string]string{}
	if raw := o.SecretFieldsValue(); raw != "" {
		_ = json.Unmarshal([]byte(raw), &values)
	}
	return values
}

// SetSecretFields encrypts the extra secret fields JSON for storage.
func (o *OAuthApp) SetSecretFields(plain string) {
	v := crypt.NewEncrypted(plain)
	o.SecretFields = &v
}

// OAuthAppForWorkspace scopes OAuth apps to a workspace.
func OAuthAppForWorkspace(workspaceID int64) func(q *model.Builder[OAuthApp]) *model.Builder[OAuthApp] {
	return func(q *model.Builder[OAuthApp]) *model.Builder[OAuthApp] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
