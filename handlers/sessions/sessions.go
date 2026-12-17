package sessions

import (
	"errors"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

// Login is the login form.
type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *Login) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

// Create shows the login page (route name: login).
func Create(r *web.Request) *web.Response {
	return renderLogin(r)
}

// Store validates credentials with login throttling. Pending and suspended
// accounts get a distinct message on the email field; unknown emails and
// wrong passwords share the generic credentials error so the form does not
// reveal which accounts exist.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}

	limit := rate.PerMinute(5)
	key := "login:" + strings.ToLower(form.Email) + "|" + r.IP()

	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("email", "Too many login attempts. Please try again in :seconds seconds."))
		}
		return web.Fail(err)
	}

	user, err := auth.Validate[models.User](r, form.Email, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	if user == nil {
		// Credentials did not match. Distinguish a real but blocked account
		// (pending/suspended) from an unknown email without leaking existence
		// to anyone who does not know the password: this branch only runs
		// after the password matched a blocked account. Validate uses the
		// active-only provider, so a blocked account with the correct
		// password still returns nil here; look it up directly to explain.
		if blocked, berr := blockedAccount(r, form); berr == nil && blocked != nil {
			_ = rate.Hit(r, key, limit)
			return web.Invalid("email", blockedMessage(blocked))
		}
		_ = rate.Hit(r, key, limit)
		return web.Invalid("email", "These credentials do not match our records.")
	}

	if err := rate.Clear(r, key); err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, user, form.Remember); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntendedRoute("dashboard")
}

// Destroy logs the user out and returns to the welcome page.
func Destroy(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/")
}

func blockedAccount(r *web.Request, form Login) (*models.User, error) {
	user, err := model.Query[models.User]().WhereEq("email", form.Email).First(r)
	if err != nil {
		return nil, err
	}
	// Only explain when the password actually matches this blocked account,
	// so probing an email with a wrong password learns nothing.
	if !user.CanAccess() && passwordMatches(r, &user, form.Password) {
		return &user, nil
	}
	return nil, nil
}

func passwordMatches(r *web.Request, user *models.User, password string) bool {
	// Reuse the framework hasher through Validate-by-id is not exposed; check
	// via a second Validate is impossible for blocked accounts (provider
	// filters them). Use the hash package directly.
	return hash.Check(password, user.AuthPassword())
}

func blockedMessage(u *models.User) string {
	switch u.Status {
	case models.UserStatusPending:
		return "Your account is awaiting approval by an administrator."
	case models.UserStatusSuspended:
		return "Your account has been suspended."
	default:
		return "These credentials do not match our records."
	}
}
func renderLogin(r *web.Request) *web.Response {
	return inertia.Render("auth/Login")
}
