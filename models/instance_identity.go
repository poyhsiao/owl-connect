package models

// InstanceIdentity is this deployment's identity at the managed SaaS service
// (GLOSSARY: Instance Identity). It is deployment-level data, not a Workspace
// resource: it must never be returned by a workspace-scoped query (ADR-0012).
type InstanceIdentity struct {
	ID         int64  `json:"id"`
	InstanceID string `json:"instance_id"`
}

func (InstanceIdentity) TableName() string { return "instance_identity" }
