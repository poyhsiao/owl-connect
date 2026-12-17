package models

import "strconv"

// AuthIdentifier returns the token id as text so RuntimeToken satisfies
// auth.Authenticatable for the Bearer-token guard (auth.Via) on /v1.
func (t RuntimeToken) AuthIdentifier() string {
	return strconv.FormatInt(t.ID, 10)
}

// AuthPassword is always empty: runtime tokens are not passwords and must
// never authenticate a password login.
func (t RuntimeToken) AuthPassword() string { return "" }

// AuthRememberToken is always empty for the same reason.
func (t RuntimeToken) AuthRememberToken() string { return "" }
