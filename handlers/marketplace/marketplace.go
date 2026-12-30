package marketplace

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/models"
	"app/policies"
	"app/services"
	"app/services/catalog"
)

func authorizeDeployment(r *web.Request) *web.Response {
	if err := auth.Authorize(r, policies.ViewDeployment()); err != nil {
		return web.Fail(err)
	}

	return nil
}

// Show handles GET /api/marketplace.
func Show(r *web.Request) *web.Response {
	if failure := authorizeDeployment(r); failure != nil {
		return failure
	}
	state, err := services.From(r).Marketplace.State(r)
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(state)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

// Discovery handles GET /api/marketplace/discovery.
func Discovery(r *web.Request) *web.Response {
	if failure := authorizeDeployment(r); failure != nil {
		return failure
	}
	summary, err := services.From(r).Marketplace.DefaultDiscovery(r)
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(summary)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

// Store handles PUT and PATCH /api/marketplace.
func Store(r *web.Request) *web.Response {
	if failure := authorizeDeployment(r); failure != nil {
		return failure
	}
	body, err := r.JSON[map[string]any]()
	if err != nil {
		return invalidInput("Invalid JSON body.")
	}
	input := catalog.MarketplaceConfigInput{}
	if value, ok := body["discoveryUrl"]; ok {
		text, ok := value.(string)
		if !ok {
			return invalidInput("discoveryUrl must be a string.")
		}
		input.DiscoveryURL = &text
	}
	if value, ok := body["apiKey"]; ok {
		text, ok := value.(string)
		if !ok {
			return invalidInput("apiKey must be a string.")
		}
		input.APIKey = &text
	}
	if value, ok := body["enabled"]; ok {
		enabled, ok := value.(bool)
		if !ok {
			return invalidInput("enabled must be a boolean.")
		}
		input.Enabled = &enabled
	}
	state, err := services.From(r).Marketplace.Configure(r, input)
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(state)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

// Destroy handles DELETE /api/marketplace.
func Destroy(r *web.Request) *web.Response {
	if failure := authorizeDeployment(r); failure != nil {
		return failure
	}
	state, err := services.From(r).Marketplace.Remove(r)
	if err != nil {
		return fail(err)
	}

	return web.JSON(state)
}

// Preferences handles GET /api/provider-preferences.
func Preferences(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	preferences, err := services.From(r).Marketplace.ListProviderPreferences(r, token.WorkspaceID)
	if err != nil {
		return fail(err)
	}

	return web.JSON(preferences)
}

// UpdatePreference handles PATCH /api/provider-preferences/{service}.
func UpdatePreference(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	body, err := r.JSON[map[string]any]()
	if err != nil {
		return invalidInput("enabled must be a boolean.")
	}
	enabled, ok := body["enabled"].(bool)
	if !ok {
		return invalidInput("enabled must be a boolean.")
	}
	preference, err := services.From(r).Marketplace.SetProviderEnabled(r, token.WorkspaceID, r.PathValue("service"), enabled)
	if err != nil {
		return fail(err)
	}

	return web.JSON(preference)
}

func invalidInput(message string) *web.Response {
	resp := web.JSON(map[string]any{"errorCode": "invalid_input", "error": message})
	resp.Status = http.StatusBadRequest

	return resp
}

func fail(err error) *web.Response {
	var marketplaceErr *catalog.MarketplaceError
	if errors.As(err, &marketplaceErr) {
		status := marketplaceErr.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		resp := web.JSON(map[string]any{"errorCode": marketplaceErr.Code, "error": marketplaceErr.Message})
		resp.Status = status
		if marketplaceErr.RetryAfter != "" && (status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable || status == http.StatusBadGateway) {
			resp.Header.Set("Retry-After", marketplaceErr.RetryAfter)
		}

		return resp
	}

	return web.Fail(err)
}
