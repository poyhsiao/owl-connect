package console

import (
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/contract"
)

// providerView adds discovery scenario metadata to the runtime catalog
// provider. Scenario is derived from the upstream categories because the
// generated catalog metadata does not carry an explicit scenario column.
type providerView struct {
	*contract.Provider
	Scenario string `json:"scenario"`
}

// ProviderDetail renders the /console/providers/{service} detail page.
func ProviderDetail(r *web.Request) *web.Response {
	return Show(r, "provider-detail", models.PermissionConnectionsRead)
}

func providerData(r *web.Request, workspaceID int64) (inertia.Props, error) {
	cat := services.From(r).Catalog
	if cat == nil {
		return inertia.Props{
			"providers":      []any{},
			"connections":    []any{},
			"oauthProviders": []any{},
		}, nil
	}
	enabled := cat.EnabledProviders(r, workspaceID)
	providers := make([]providerView, 0, len(enabled))
	for _, provider := range cat.Providers() {
		if enabled[provider.Service] {
			providers = append(providers, newProviderView(provider))
		}
	}
	connections, err := workspaceConnections(r, workspaceID, "")
	if err != nil {
		return nil, err
	}
	oauthProviders, err := services.From(r).Connections.ListOAuthProviders(r, workspaceID)
	if err != nil {
		return nil, err
	}

	return inertia.Props{
		"providers":      providers,
		"connections":    connections,
		"oauthProviders": oauthProviders,
	}, nil
}

func providerDetailData(r *web.Request, workspaceID int64, service string) (inertia.Props, error) {
	cat := services.From(r).Catalog
	if cat == nil {
		return nil, contract.ErrServiceNotFound
	}
	provider, ok := cat.Provider(service)
	if !ok || !cat.EnabledProviders(r, workspaceID)[service] {
		return nil, contract.ErrServiceNotFound
	}
	connections, err := workspaceConnections(r, workspaceID, service)
	if err != nil {
		return nil, err
	}
	oauthProvider, err := services.From(r).Connections.OAuthProviderSummaryFor(r, workspaceID, service)
	if err != nil {
		return nil, err
	}

	return inertia.Props{
		"detail":         newProviderView(provider),
		"connections":    connections,
		"oauthProvider":  oauthProvider,
		"oauthProviders": []any{},
		"providers":      []any{},
	}, nil
}

func workspaceConnections(r *web.Request, workspaceID int64, provider string) ([]models.Connection, error) {
	query := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(workspaceID))
	if provider != "" {
		query = query.WhereEq("provider", provider)
	}
	all, err := query.OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	connections := make([]models.Connection, 0, len(all))
	for _, connection := range all {
		if connection.Status != models.ConnectionRetired {
			connections = append(connections, connection)
		}
	}

	return connections, nil
}

func newProviderView(provider *contract.Provider) providerView {
	return providerView{Provider: provider, Scenario: providerScenario(provider)}
}

func providerScenario(provider *contract.Provider) string {
	categories := make(map[string]bool, len(provider.Categories))
	for _, category := range provider.Categories {
		categories[strings.ToLower(strings.TrimSpace(category))] = true
	}
	has := func(names ...string) bool {
		for _, name := range names {
			if categories[name] {
				return true
			}
		}
		return false
	}
	switch {
	case has("ai", "artificial intelligence"):
		return "ai"
	case has("e-commerce", "cross-border e-commerce", "cross border e-commerce", "cross-border ecommerce", "location"):
		return "cross-border-ecommerce"
	case has("finance"):
		return "investment"
	case has("storage", "data & analytics", "analytics"):
		return "data-storage"
	case has("developer tools", "infrastructure"):
		return "developer"
	case has("marketing", "advertising", "sales"):
		return "marketing"
	case has("communication", "social", "media", "documents", "documents & content"):
		return "communication"
	case has("productivity", "project management", "crm", "erp", "human resources", "subscriptions", "design", "design & media", "security", "security & identity"):
		return "productivity"
	default:
		return "other"
	}
}
