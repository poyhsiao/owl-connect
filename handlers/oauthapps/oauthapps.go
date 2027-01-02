package oauthapps

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
	"app/services"
	connectionsvc "app/services/connections"
)

type oauthAppForm struct {
	Provider        string            `json:"provider"`
	ClientID        string            `json:"client_id"`
	ClientSecret    string            `json:"client_secret"`
	RequestedScopes []string          `json:"requested_scopes"`
	RedirectURI     string            `json:"redirect_uri"`
	Extra           map[string]string `json:"extra"`
	ClearSecrets    []string          `json:"clear_secrets"`
}

func (f *oauthAppForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Provider, rule.Required, rule.Max(100)),
		rule.Field(&f.ClientID, rule.Required, rule.Max(500)),
		rule.Field(&f.ClientSecret, rule.Max(2000)),
		rule.Field(&f.RequestedScopes, rule.Max(100), rule.Each(rule.Max(500))),
		rule.Field(&f.RedirectURI, rule.Max(2048)),
		rule.Field(&f.ClearSecrets, rule.Max(100), rule.Each(rule.Max(100))),
	)
}

// Store creates or updates the Workspace's OAuth App for a provider. Requires
// oauth_apps.write.
func Store(r *web.Request) *web.Response {
	scope, failure := middleware.GuardCurrent(r, models.PermissionOAuthAppsWrite, true)
	if failure != nil {
		return failure
	}
	form, err := r.Validate[oauthAppForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := services.From(r).Connections.UpsertOAuthApp(r, scope.WorkspaceID(), connectionsvc.OAuthAppInput{
		Provider:        form.Provider,
		ClientID:        form.ClientID,
		ClientSecret:    form.ClientSecret,
		RequestedScopes: form.RequestedScopes,
		RedirectURI:     form.RedirectURI,
		Extra:           form.Extra,
		ClearSecrets:    form.ClearSecrets,
	}); err != nil {
		var fieldError *connectionsvc.OAuthAppFieldError
		if errors.As(err, &fieldError) {
			return web.Invalid(fieldError.Field, fieldError.Message)
		}
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "OAuth app saved.")

	return web.Redirect("/console/oauth-apps")
}

// Destroy deletes the Workspace's OAuth App. Requires oauth_apps.write.
func Destroy(r *web.Request) *web.Response {
	scope, failure := middleware.GuardCurrent(r, models.PermissionOAuthAppsWrite, true)
	if failure != nil {
		return failure
	}
	appID, err := r.PathInt("app")
	if err != nil {
		return web.Fail(err)
	}
	if err := services.From(r).Connections.DeleteOAuthApp(r, scope.WorkspaceID(), appID); err != nil {
		if errors.Is(err, connectionsvc.ErrOAuthAppNotFound) {
			return web.Abort(404)
		}
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "OAuth app deleted.")

	return web.Redirect("/console/oauth-apps")
}
