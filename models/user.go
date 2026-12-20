package models

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/mail"
	"go.laravel.com/model"
)

// UserStatus is the lifecycle state of an account.
// pending is the post-registration state (cannot log in) until a SuperAdmin approves.
type UserStatus string

const (
	UserStatusPending   UserStatus = "pending"
	UserStatusActive    UserStatus = "active"
	UserStatusSuspended UserStatus = "suspended"
)

type User struct {
	model.Model

	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at,omitempty"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	Status          UserStatus `json:"status" db:"status,default"`
	SuspendedAt     *time.Time `json:"suspended_at,omitempty"`
	IsSuperAdmin    bool       `json:"is_super_admin" db:"is_super_admin,default"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}
	return *u.RememberToken
}

// HasVerifiedEmail implements the email verification contract.
func (u User) HasVerifiedEmail() bool {
	return u.EmailVerifiedAt != nil
}

// EmailForVerification implements the email verification contract.
func (u User) EmailForVerification() string {
	return u.Email
}

// MailAddress implements the email verification contract.
func (u User) MailAddress() mail.Address {
	return mail.Address{Name: u.Name, Email: u.Email}
}

// IsActive reports whether the account may sign in (ADR-0007): only active
// accounts can log in; pending accounts wait for SuperAdmin approval and
// suspended accounts are blocked even if they previously signed in.
func (u User) IsActive() bool {
	return u.Status == UserStatusActive
}

// CanAccess reports whether the account may use the application at all.
// It is the single gate used by the auth middleware and login handler so
// pending/suspended accounts never enter a session.
func (u User) CanAccess() bool {
	return u.IsActive()
}

// CurrentUser returns the authenticated user from the request context, or nil for guests.
func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

// TableName overrides the default user table name.
func (User) TableName() string { return "users" }

// String renders a safe representation without secrets.
func (u User) String() string {
	return fmt.Sprintf("User{ID:%d Email:%s Status:%s}", u.ID, u.Email, u.Status)
}
