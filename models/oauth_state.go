package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// OAuthState is a pending local OAuth2 authorization (ADR-0005/#296). The
// state value is the single-use capability the provider callback carries; the
// PKCE verifier is encrypted at rest.
type OAuthState struct {
	ID                     string                   `json:"state" db:"state"`
	WorkspaceID            int64                    `json:"workspace_id"`
	Provider               string                   `json:"provider"`
	ConnectionName         string                   `json:"connection_name"`
	OAuthAppID             int64                    `json:"oauth_app_id" db:"oauth_app_id"`
	FlowSecretHash         string                   `json:"-" db:"flow_secret_hash"`
	PKCEVerifier           *crypt.Encrypted[string] `json:"-" db:"pkce_verifier"`
	RedirectURI            string                   `json:"redirect_uri"`
	RequestedScopes        db.JSON[[]string]        `json:"requested_scopes,omitempty"`
	ConnectionRequestState string                   `json:"connection_request_state"`
	RetirementGeneration   int64                    `json:"retirement_generation" db:"retirement_generation,default"`
	ExpiresAt              time.Time                `json:"expires_at"`
	CreatedAt              time.Time                `json:"created_at"`
	UpdatedAt              time.Time                `json:"updated_at"`
}

// TableName overrides the default o_auth_states derivation.
func (OAuthState) TableName() string { return "oauth_states" }

func (s *OAuthState) PKCEVerifierValue() string {
	if s.PKCEVerifier == nil {
		return ""
	}
	return s.PKCEVerifier.Value
}

func (s *OAuthState) SetPKCEVerifier(plain string) {
	v := crypt.NewEncrypted(plain)
	s.PKCEVerifier = &v
}

// OAuthStateForWorkspace scopes OAuth states to a workspace.
func OAuthStateForWorkspace(workspaceID int64) func(q *model.Builder[OAuthState]) *model.Builder[OAuthState] {
	return func(q *model.Builder[OAuthState]) *model.Builder[OAuthState] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
