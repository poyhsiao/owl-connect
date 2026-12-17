package verification

import (
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
)

// Notice renders the verify-your-email page (route: verification.notice).
func Notice(r *web.Request) *web.Response {
	return inertia.Render("auth/VerifyEmail")
}

// Verify handles the signed link (route: verification.verify needs {id}/{hash}).
// Expired or tampered links return to the notice page with a status flash
// instead of a bare 403 error page.
func Verify(r *web.Request) *web.Response {
	_, err := auth.VerifyEmail[models.User](r)
	switch {
	case errors.Is(err, urls.ErrExpired), errors.Is(err, urls.ErrInvalidSignature),
		errors.Is(err, auth.ErrInvalidVerificationLink):
		inertia.Flash(r, "status", "That verification link has expired or is invalid. Please request a new one.")
		return web.RedirectRoute("verification.notice")
	case err != nil:
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Your email is verified.")

	return auth.RedirectIntended("/dashboard")
}

// Resend queues a fresh verification link for the current user.
func Resend(r *web.Request) *web.Response {
	user := models.CurrentUser(r.Context())
	if user == nil {
		return web.RedirectRoute("login")
	}

	if err := auth.SendVerificationLink(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "A new verification link has been sent.")

	return web.Back()
}
