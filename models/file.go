package models

import (
	"time"

	"go.laravel.com/model"
)

// File statuses. Transit files are execution input/output and expire; active
// files belong to the workspace until deleted.
const (
	FileStatusActive  = "active"
	FileStatusTransit = "transit"
)

// FileRecord tracks content in S3-compatible storage under a workspace prefix (ADR-0008).
type FileRecord struct {
	model.Model

	ID          int64      `json:"id"`
	WorkspaceID int64      `json:"workspace_id"`
	Disk        string     `json:"disk" db:"disk,default"`
	Path        string     `json:"path"`
	Filename    string     `json:"filename"`
	Mime        *string    `json:"mime,omitempty"`
	Size        int64      `json:"size" db:"size,default"`
	Status      string     `json:"status" db:"status,default"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (FileRecord) TableName() string { return "files" }

// ForWorkspace scopes files to a workspace.
func FileForWorkspace(workspaceID int64) func(q *model.Builder[FileRecord]) *model.Builder[FileRecord] {
	return func(q *model.Builder[FileRecord]) *model.Builder[FileRecord] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}

// StoragePrefix returns the S3 prefix isolating this workspace's files.
func (f *FileRecord) StoragePrefix() string {
	return "workspaces/" + itoa(f.WorkspaceID) + "/"
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	digits := []byte{}
	for v > 0 {
		digits = append([]byte{byte('0' + v%10)}, digits...)
		v /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}
