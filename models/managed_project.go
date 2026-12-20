package models

import "go.laravel.com/crypt"

// ManagedProject is the remote SaaS project identity that holds OAuth
// credentials on behalf of Workspaces (GLOSSARY: Managed Project). It is a
// deployment singleton, not a Workspace and not an isolation boundary: the
// project key is encrypted at rest and never logged or serialized.
type ManagedProject struct {
	ID               int64                    `json:"id"`
	ManagedProjectID string                   `json:"managed_project_id"`
	ProjectID        string                   `json:"project_id"`
	BaseURL          string                   `json:"base_url"`
	Value            *crypt.Encrypted[string] `json:"-" db:"value"`
	// CleanupPaused is the Unix second until which remote cleanup is paused,
	// or 0 when it runs. The pause is time-boxed so a corrected project key
	// resumes cleanup without manual SQL.
	CleanupPaused int `json:"cleanup_paused" db:"cleanup_paused,default"`
}

func (ManagedProject) TableName() string { return "managed_project" }

// ValuePlain returns the decrypted project key, or "" when unset.
func (m *ManagedProject) ValuePlain() string {
	if m == nil || m.Value == nil {
		return ""
	}

	return m.Value.Value
}

// SetValue encrypts the project key for storage.
func (m *ManagedProject) SetValue(plain string) {
	value := crypt.NewEncrypted(plain)
	m.Value = &value
}
