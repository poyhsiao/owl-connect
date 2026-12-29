package triggers

import (
	"go.laravel.com/web"

	"app/services"
	"app/services/contract"
)

// TriggerPermissions handles GET /v1/providers/{service}/trigger-permissions.
// It returns the provider-native permission guidance for migrated providers.
func TriggerPermissions(r *web.Request) *web.Response {
	provider, ok := services.From(r).Catalog.Provider(r.PathValue("service"))
	if !ok {
		return failTrigger(contract.ErrServiceNotFound)
	}
	permissions := provider.TriggerPermissions
	if permissions == nil {
		permissions = []contract.TriggerPermission{}
	}
	return web.JSON(permissions)
}
