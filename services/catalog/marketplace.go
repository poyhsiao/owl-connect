package catalog

import (
	"context"
	"errors"

	"app/models"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// EnabledProviders returns the catalog providers a Workspace may see: ones
// allowed by the platform marketplace setting and not disabled by the
// Workspace's own provider preference.
func (c *Catalog) EnabledProviders(ctx context.Context, workspaceID int64) map[string]bool {
	enabled := map[string]bool{}
	for _, provider := range c.Providers() {
		enabled[provider.Service] = true
	}

	setting, err := model.Query[models.MarketplaceSetting]().First(ctx)
	if err == nil && setting.Providers.V != nil {
		allowed := map[string]bool{}
		for _, service := range setting.Providers.V {
			allowed[service] = true
		}
		for service := range enabled {
			if !allowed[service] {
				delete(enabled, service)
			}
		}
	}

	preferences, err := model.Query[models.ProviderPreference]().Scope(models.ProviderPreferenceForWorkspace(workspaceID)).Get(ctx)
	if err != nil {
		return enabled
	}
	for _, preference := range preferences {
		if !preference.Enabled {
			delete(enabled, preference.Service)
		}
	}

	return enabled
}

// SetProviderPreference stores whether a Workspace enables one provider.
func SetProviderPreference(ctx context.Context, workspaceID int64, service string, enabled bool) error {
	query := model.Query[models.ProviderPreference]().Scope(models.ProviderPreferenceForWorkspace(workspaceID)).WhereEq("service", service)
	preference, err := query.First(ctx)
	if err != nil {
		var notFound *db.NotFoundError
		if !errors.As(err, &notFound) {
			return err
		}
		preference = models.ProviderPreference{WorkspaceID: workspaceID, Service: service, Enabled: enabled}
		return model.Create(ctx, &preference)
	}
	_, err = model.Query[models.ProviderPreference]().WhereEq("id", preference.ID).Update(ctx, db.Values{"enabled": enabled})

	return err
}
