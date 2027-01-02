package models

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/model"
)

// Users is the authentication user provider. It embeds the default
// ModelUsers but only returns active accounts (ADR-0007): pending accounts
// cannot sign in until a SuperAdmin approves them, and suspended accounts
// lose their session on the next request.
type Users struct {
	auth.ModelUsers[User]
}

// Find returns the active user with the given ID, or nil when the account
// is pending or suspended (which signs them out of the session guard).
func (Users) Find(ctx context.Context, id string) (*User, error) {
	user, err := model.Query[User]().WhereEq("status", UserStatusActive).Find(ctx, id)
	return auth.Found(&user, err)
}

// FindForLogin returns the active user matching the email login, or nil
// when no active account matches. Pending and suspended accounts are
// indistinguishable from an unknown email at this layer.
func (Users) FindForLogin(ctx context.Context, login string) (*User, error) {
	user, err := model.Query[User]().WhereEq("email", login).WhereEq("status", UserStatusActive).First(ctx)
	return auth.Found(&user, err)
}
