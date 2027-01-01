package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/approvals"
	"app/handlers/connections"
	"app/handlers/console"
	"app/handlers/dashboard"
	markethandler "app/handlers/marketplace"
	"app/handlers/oauthapps"
	"app/handlers/passwords"
	"app/handlers/registrations"
	"app/handlers/runtimepolicy"
	"app/handlers/saasproject"
	"app/handlers/sessions"
	"app/handlers/verification"
	"app/handlers/welcome"
	"app/handlers/workspaces"
	"app/handlers/workspacetokens"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	// Public completion callback for hosted OAuth: the browser returns from
	// the SaaS provider with only the opaque request state.
	route.Get("/oauth/saas/complete", connections.SaasComplete)
	route.Get("/oauth/callback", connections.OAuthCallback)

	// Guest-only auth pages: an already signed-in user goes to their home.
	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
		route.Get("/register", registrations.Create)
		route.Post("/register", registrations.Store)
		route.Get("/forgot-password", passwords.ShowForgotPassword)
		route.Post("/forgot-password", passwords.SendResetLink)
		route.Get("/reset-password/{token}", passwords.ShowResetPassword).Name("password.reset")
		route.Post("/reset-password", passwords.ResetPassword)
	})

	// Email verification (signed links; verify route needs {id}/{hash}).
	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/email/verify", verification.Notice).Name("verification.notice")
		route.Post("/email/verification-notification", verification.Resend).Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-resend"))
		route.Get("/email/verify/{id}/{hash}", verification.Verify).Name("verification.verify").Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-verify"))

		route.Post("/logout", sessions.Destroy).Name("logout")
		route.Post("/workspaces/{workspace}/switch", workspaces.Switch)

		route.Get("/admin/approvals", approvals.Index)
		route.Post("/admin/approvals/{user}/decide", approvals.Decide)
	})

	// Authenticated home. Verification is enforced by RequireVerifiedEmail so
	// unverified users land on the notice page instead of the dashboard.
	route.Middleware(auth.Authenticate{}, auth.RequireVerifiedEmail{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", dashboard.Show).Name("dashboard")
		route.Get("/console/overview", console.Overview)
		route.Get("/console/providers", console.Providers)
		route.Get("/console/providers/{service}", console.ProviderDetail)
		route.Get("/providers/{service}", console.ProviderDetail)
		route.Get("/console/oauth-apps", console.OAuthApps)
		route.Post("/console/oauth-apps", oauthapps.Store)
		route.Post("/console/oauth-apps/{app}/delete", oauthapps.Destroy)
		route.Get("/console/actions", console.Actions)
		route.Get("/api/console/actions", console.ActionsIndex)
		route.Get("/api/console/actions/{actionId}", console.ActionDetail)
		route.Post("/api/console/actions/{actionId}/debug", console.DebugAction)
		route.Get("/console/actions/{actionId}/agent.md", console.ActionAgentMarkdown)
		route.Get("/console/runs", console.Runs)
		route.Get("/api/console/runs", console.RunsIndex)
		route.Get("/console/access", console.Access)
		route.Get("/console/resources", console.Resources)
		route.Get("/console/settings", console.Settings)
		route.Get("/console/deployment", console.Deployment)
		// Deployment-level SaaS and Marketplace configuration. These routes
		// require a signed-in platform SuperAdmin session, not a Workspace
		// Runtime Token.
		route.Get("/api/oauth/managed-project", saasproject.Show)
		route.Put("/api/oauth/managed-project", saasproject.Update)
		route.Delete("/api/oauth/managed-project", saasproject.Destroy)
		route.Get("/api/oauth/managed-project/provider-configs", saasproject.ProviderConfigs)
		route.Get("/api/oauth/sources/{service}", saasproject.SourceShow)
		route.Put("/api/oauth/sources/{service}", saasproject.SourceUpdate)
		route.Get("/api/marketplace", markethandler.Show)
		route.Get("/api/marketplace/discovery", markethandler.Discovery)
		route.Put("/api/marketplace", markethandler.Store)
		route.Patch("/api/marketplace", markethandler.Store)
		route.Delete("/api/marketplace", markethandler.Destroy)
		route.Post("/console/members", console.StoreMember)
		route.Post("/console/members/{member}/role", console.UpdateMemberRole)
		route.Post("/console/roles", console.StoreRole)
		route.Post("/console/roles/{role}/permissions", console.UpdateRolePermissions)
		route.Post("/console/settings", console.UpdateSettings)
		route.Post("/console/provider-preferences", console.UpdateProviderPreference)
		route.Get("/workspaces/{workspace}/tokens", workspacetokens.Index)
		route.Post("/workspaces/{workspace}/tokens", workspacetokens.Store)
		route.Post("/workspaces/{workspace}/tokens/{token}/revoke", workspacetokens.Revoke)
		route.Post("/workspaces/{workspace}/tokens/{token}/grants", runtimepolicy.UpdateTokenGrants)
		route.Post("/workspaces/{workspace}/policy", runtimepolicy.Update)
		route.Get("/console/connections", connections.Index)
		route.Post("/console/connections/requests", connections.StoreRequest)
		route.Post("/console/connections/requests/complete", connections.Update)
		route.Post("/console/connections/{connection}/credential", connections.UpdateCredential)
		route.Post("/console/connections/{connection}/retire", connections.Destroy)
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
