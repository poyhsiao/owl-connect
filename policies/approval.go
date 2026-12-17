package policies

import (
	"context"

	"go.laravel.com/auth"

	"app/models"
)

// ViewApprovals allows only platform SuperAdmins to review pending
// registrations (ADR-0007/GLOSSARY: approval is never delegated).
// A SuperAdmin still cannot read workspace data through this ability;
// workspace isolation is enforced separately (ADR-0006).
func ViewApprovals() auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error {
		return auth.Allow(user.IsSuperAdmin)
	}
}

// ApproveUser permits approving (or rejecting) a pending account. Only a
// SuperAdmin may decide; the target must currently be pending.
func ApproveUser(target *models.User) auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error {
		if !user.IsSuperAdmin {
			return auth.Allow(false)
		}
		return auth.Allow(target.Status == models.UserStatusPending)
	}
}
