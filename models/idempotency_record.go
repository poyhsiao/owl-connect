package models

import (
	"time"
)

type IdempotencyRecord struct {
	ID            int64     `json:"id"`
	WorkspaceID   int64     `json:"workspace_id"`
	Scope         string    `json:"scope"`
	Key           string    `json:"key"`
	RequestHash   *string   `json:"request_hash,omitempty"`
	ResponseBody  *string   `json:"response_body,omitempty"`
	ResponseStatus *int     `json:"response_status,omitempty"`
	ExpiresAt     time.Time `json:"expires_at"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
