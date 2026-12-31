package runtime

import (
	"strconv"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/contract"
	runtimesvc "app/services/runtime"
)

// connectedApp is the public, credential-free view of a workspace Connection.
type connectedApp struct {
	ID                string                    `json:"id"`
	Service           string                    `json:"service"`
	Alias             string                    `json:"alias"`
	Status            string                    `json:"status"`
	AuthType          models.ConnectionAuthType `json:"authType"`
	DisplayName       string                    `json:"displayName,omitempty"`
	AccountLabel      string                    `json:"accountLabel,omitempty"`
	ProviderAccountID string                    `json:"providerAccountId,omitempty"`
	IsDefault         bool                      `json:"isDefault"`
	Virtual           bool                      `json:"virtual,omitempty"`
	Marketplace       *marketplaceIdentity      `json:"marketplace,omitempty"`
}

// virtualNoAuthID is the stable id of a synthesized no_auth connection; it
// mirrors the reference `${service}:${connectionName}` shape.
func virtualNoAuthID(service, name string) string {
	return service + ":" + name
}

type marketplaceIdentity struct {
	ID      string `json:"id"`
	Pricing string `json:"pricing"`
}

func publicApp(c models.Connection, p *contract.Provider) connectedApp {
	name := c.Name
	if name == "" {
		name = "default"
	}
	status := string(c.Status)
	if c.Status != models.ConnectionActive && c.Status != models.ConnectionReauthRequired {
		status = "disconnected"
	}
	app := connectedApp{
		ID:        strconv.FormatInt(c.ID, 10),
		Service:   c.Provider,
		Alias:     name,
		Status:    status,
		AuthType:  c.AuthType,
		IsDefault: name == "default",
	}
	if c.ProviderAccountID != nil {
		app.AccountLabel = *c.ProviderAccountID
		app.ProviderAccountID = *c.ProviderAccountID
	}
	if p != nil {
		app.DisplayName = p.DisplayName
	}

	return app
}

func workspaceApps(r *web.Request, scope *runtimesvc.Scope) ([]connectedApp, error) {
	token := r.User[models.RuntimeToken]()
	svc := services.From(r)
	rows, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(token.WorkspaceID)).
		OrderBy("id").
		Get(r)
	if err != nil {
		return nil, err
	}

	apps := make([]connectedApp, 0, len(rows))
	connectedServices := map[string]bool{}
	for _, c := range rows {
		if c.AuthType != models.AuthNoAuth && scope.CheckConnection(c.Name) != nil {
			continue
		}
		connectedServices[c.Provider] = true
		p, _ := svc.Catalog.Provider(c.Provider)
		apps = append(apps, publicApp(c, p))
	}
	storedServices := make(map[string]bool, len(rows))
	for _, c := range rows {
		storedServices[c.Provider] = true
	}
	// Providers that accept no_auth expose a virtual default connection when
	// the Workspace has no stored connection for them (reference
	// connection-service.ts summarizeProviderConnections); no_auth connections
	// ignore connection grants.
	for _, p := range svc.Catalog.Providers() {
		if storedServices[p.Service] || !runtimesvc.ProviderSupportsNoAuth(p) {
			continue
		}
		apps = append(apps, connectedApp{
			ID:          virtualNoAuthID(p.Service, "default"),
			Service:     p.Service,
			Alias:       "default",
			Status:      string(models.ConnectionActive),
			AuthType:    models.AuthNoAuth,
			DisplayName: p.DisplayName,
			IsDefault:   true,
			Virtual:     true,
		})
	}
	marketplaceApps, err := marketplaceConnectedApps(r, scope, token.WorkspaceID, connectedServices)
	if err != nil {
		return nil, err
	}

	return append(apps, marketplaceApps...), nil
}

func marketplaceConnectedApps(r *web.Request, scope *runtimesvc.Scope, workspaceID int64, storedServices map[string]bool) ([]connectedApp, error) {
	marketplace := services.From(r).Marketplace
	if marketplace == nil {
		return nil, nil
	}
	virtual, err := marketplace.VirtualConnections(r, workspaceID)
	if err != nil {
		return nil, err
	}
	if len(virtual) == 0 {
		return nil, nil
	}
	marketplaceID, _ := marketplace.MarketplaceID()
	apps := make([]connectedApp, 0, len(virtual))
	for _, item := range virtual {
		if scope.CheckConnection(item.Alias) != nil {
			continue
		}
		provider, _ := services.From(r).Catalog.Provider(item.Service)
		displayName := ""
		if provider != nil {
			displayName = provider.DisplayName
		}
		isDefault := !storedServices[item.Service]
		if provider != nil && runtimesvc.ProviderSupportsNoAuth(provider) && !storedServices[item.Service] {
			// The virtual no_auth connection is the provider's default.
			isDefault = false
		}
		apps = append(apps, connectedApp{
			ID:                item.ID,
			Service:           item.Service,
			Alias:             item.Alias,
			Status:            string(models.ConnectionActive),
			AuthType:          models.AuthMarketplace,
			DisplayName:       displayName,
			AccountLabel:      item.DisplayName,
			ProviderAccountID: item.ID,
			IsDefault:         isDefault,
			Marketplace:       &marketplaceIdentity{ID: marketplaceID, Pricing: item.Pricing},
		})
	}

	return apps, nil
}

func runtimeScope(r *web.Request) (*runtimesvc.Scope, error) {
	return runtimesvc.ScopeFor(r, r.User[models.RuntimeToken]())
}

// ListApps handles GET /v1/apps with policy-filtered connected apps.
func ListApps(r *web.Request) *web.Response {
	scope, err := runtimeScope(r)
	if err != nil {
		return failRuntime(err)
	}
	apps, err := workspaceApps(r, scope)
	if err != nil {
		return failRuntime(err)
	}

	return web.JSON(apps)
}

// ListAuthenticatedApps handles GET /v1/apps/authenticated.
func ListAuthenticatedApps(r *web.Request) *web.Response {
	scope, err := runtimeScope(r)
	if err != nil {
		return failRuntime(err)
	}
	apps, err := workspaceApps(r, scope)
	if err != nil {
		return failRuntime(err)
	}

	authenticated := make(map[string]bool)
	for _, app := range apps {
		if app.Status == string(models.ConnectionActive) && app.AuthType != models.AuthNoAuth {
			authenticated[app.Service] = true
		}
	}
	requested := r.URL.Query()["service"]
	if len(requested) == 0 {
		requested = make([]string, 0, len(authenticated))
		for service := range authenticated {
			requested = append(requested, service)
		}
	}
	servicesList := make([]string, 0, len(requested))
	for _, service := range requested {
		if authenticated[service] {
			servicesList = append(servicesList, service)
		}
	}

	return web.JSON(servicesList)
}

// ListAppsByService handles GET /v1/apps/services/{service}.
func ListAppsByService(r *web.Request) *web.Response {
	scope, err := runtimeScope(r)
	if err != nil {
		return failRuntime(err)
	}
	apps, err := workspaceApps(r, scope)
	if err != nil {
		return failRuntime(err)
	}

	service := r.PathValue("service")
	matches := make([]connectedApp, 0)
	for _, app := range apps {
		if app.Service == service {
			matches = append(matches, app)
		}
	}

	return web.JSON(matches)
}
