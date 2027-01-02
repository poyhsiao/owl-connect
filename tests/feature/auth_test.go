package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"

	"go.laravel.com/mailtest"
)

func TestGuestsSeeLoginAndRegisterPages(t *testing.T) {
	client := tests.New(t)

	client.Get("/login").AssertOK().AssertInertia("auth/Login")
	client.Get("/register").AssertOK().AssertInertia("auth/Register")
	client.Get("/forgot-password").AssertOK().AssertInertia("auth/ForgotPassword")
}

func TestActiveUserCanLogInAndReachDashboard(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertRedirect("/dashboard").
		AssertAuthenticatedAs(&user)

	client.Get("/dashboard").AssertOK().AssertInertia("Dashboard")
}

func TestWrongPasswordIsRejected(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"wrong-password"}}).
		AssertInvalid("email").
		AssertGuest()

	client.Get("/dashboard").AssertRedirect("/login")
}

func TestPendingUserCannotLogIn(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User.State(factories.Pending))

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertInvalidMessage("email", "Your account is awaiting approval by an administrator.").
		AssertGuest()
}

func TestSuspendedUserCannotLogIn(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) {
		u.Status = models.UserStatusSuspended
	})

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertInvalidMessage("email", "Your account has been suspended.").
		AssertGuest()
}

func TestPendingUserWithWrongPasswordGetsGenericError(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User.State(factories.Pending))

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"wrong-password"}}).
		AssertInvalidMessage("email", "These credentials do not match our records.")
}

// BDD registration-approval.feature scenario 1: registration creates a pending
// account that cannot sign in.
func TestRegistrationCreatesPendingAccountAndStaysSignedOut(t *testing.T) {
	client := tests.New(t)
	sent := mailtest.New(client)

	client.Post("/register", url.Values{
		"name": {"New Person"}, "email": {"new.person@example.com"},
		"password": {"new-password-1"}, "password_confirmation": {"new-password-1"},
	}).AssertRedirectToRoute("login").AssertGuest()

	client.AssertDatabaseHas("users", map[string]any{"email": "new.person@example.com", "status": "pending"})
	queued := sent.QueuedEmails()
	if len(queued) != 1 || !queued[0].HasTo("new.person@example.com") {
		t.Fatalf("queued verification emails = %d, want one to the new user", len(queued))
	}

	client.Post("/login", url.Values{"email": {"new.person@example.com"}, "password": {"new-password-1"}}).
		AssertInvalidMessage("email", "Your account is awaiting approval by an administrator.")
}

func TestRegistrationRejectsDuplicateEmail(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/register", url.Values{
		"name": {"Copy Cat"}, "email": {user.Email},
		"password": {"new-password-1"}, "password_confirmation": {"new-password-1"},
	}).AssertInvalid("email")
}

func TestUserCanLogOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertRedirect("/dashboard")
	client.Post("/logout", nil).AssertRedirect("/").AssertGuest()
	client.Get("/dashboard").AssertRedirect("/login")
}

func TestLoginIsThrottledAfterRepeatedFailures(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	// Five failed attempts fill the per-minute bucket (docs pattern).
	for range 5 {
		client.Post("/login", url.Values{"email": {user.Email}, "password": {"wrong-password"}}).AssertInvalid("email")
	}

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertInvalid("email")
}

// BDD registration-approval.feature scenarios 6
func TestLoginThrottleSharesIPv6Network(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	for _, ip := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:2::3", "2001:db8:1:2::4", "2001:db8:1:2::5"} {
		client.WithIP(ip).
			Post("/login", url.Values{"email": {user.Email}, "password": {"wrong-password"}}).
			AssertInvalid("email")
	}

	client.WithIP("2001:db8:1:2::6").WithHeader("Accept", "application/json").
		Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertStatus(429)
}

func TestUnverifiedUserIsSentToVerificationNotice(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User.State(factories.Unverified))

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertRedirect("/dashboard")
	// Dashboard requires a verified email, so the next visit lands on notice.
	client.Get("/dashboard").AssertRedirect("/email/verify")
}

func TestSignedInUserIsRedirectedAwayFromLogin(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/login").AssertRedirect("/dashboard")
}
