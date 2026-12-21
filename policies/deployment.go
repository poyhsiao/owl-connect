package policies

import (
	"context"

	"go.laravel.com/auth"

	"app/models"
)

// ViewDeployment allows only platform SuperAdmins to read deployment-level
// identity. It grants no Workspace access (ADR-0006).
func ViewDeployment() auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error {
		return auth.Allow(user.IsSuperAdmin)
	}
}
