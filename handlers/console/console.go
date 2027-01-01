package console

import (
	"encoding/json"
	"errors"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
	"app/policies"
	"app/services"
	"app/services/catalog"
	runsvc "app/services/runs"
	"app/services/runtime"
	"app/services/workspace"
)

type localeQuery struct {
	Locale string `json:"locale"`
}

type memberForm struct {
	Email  string `json:"email"`
	RoleID int64  `json:"role_id"`
}

func (f *memberForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.RoleID, rule.Required),
	)
}

type roleForm struct {
	Name        string  `json:"name"`
	Permissions []int64 `json:"permissions"`
}

func (f *roleForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(80)),
		rule.Field(&f.Permissions, rule.Required),
	)
}

type permissionForm struct {
	Permissions []int64 `json:"permissions"`
}

func (f *permissionForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Permissions, rule.Required))
}

type settingsForm struct {
	Timezone string `json:"timezone"`
	Locale   string `json:"locale"`
}

type providerPreferenceForm struct {
	Service string `json:"service"`
	Enabled bool   `json:"enabled"`
}

func (f *providerPreferenceForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Service, rule.Required, rule.Max(80)),
	)
}

type roleSelectionForm struct {
	RoleID int64 `json:"role_id"`
}

func (f *roleSelectionForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.RoleID, rule.Required))
}

func (f *settingsForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Timezone, rule.Required, rule.Max(100)),
		rule.Field(&f.Locale, rule.Max(20)),
	)
}

type memberView struct {
	ID          int64    `json:"id"`
	UserID      int64    `json:"userID"`
	RoleID      int64    `json:"roleID"`
	Email       string   `json:"email"`
	Name        string   `json:"name"`
	RoleName    string   `json:"roleName"`
	Permissions []string `json:"permissions"`
}

type roleView struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Description *string  `json:"description,omitempty"`
	IsTemplate  bool     `json:"isTemplate"`
	Permissions []string `json:"permissions"`
}

// WorkspaceScope is the request-scoped Workspace boundary shared by Console,
// Connection and runtime-token handlers.
type WorkspaceScope = middleware.WorkspaceScope

// guard resolves the request's Workspace once and enforces permission on it.
func guard(r *web.Request, permission string, requireWorkspace bool) (*WorkspaceScope, *web.Response) {
	return middleware.GuardCurrent(r, permission, requireWorkspace)
}

// Show renders one Console section. Every section resolves the workspace from
// membership and checks the named permission; SuperAdmin alone never grants access.
func Show(r *web.Request, section, permission string) *web.Response {
	scope, failure := guard(r, permission, false)
	if failure != nil {
		return failure
	}

	base, err := consoleBase(r, section)
	if err != nil {
		return web.Fail(err)
	}

	if scope.Access == nil {
		base["workspace"] = nil
		return inertia.Render("console/Console", base)
	}

	base["workspace"] = scope.Access.Workspace
	base["permissions"] = scope.Access.PermissionKeys()

	locale, _ := base["locale"].(string)
	data, err := sectionData(r, section, scope, locale)
	if err != nil {
		return web.Fail(err)
	}
	base["data"] = data

	return inertia.Render("console/Console", base)
}

// consoleBase builds the props every Console section shares.
func consoleBase(r *web.Request, section string) (inertia.Props, error) {
	user := models.CurrentUser(r.Context())
	workspaces, err := workspace.ListWorkspaces(r, user)
	if err != nil {
		return nil, err
	}
	var query localeQuery
	if err := r.QueryInto(&query); err != nil {
		return nil, err
	}
	locale := query.Locale
	if locale != "zh-TW" {
		locale = "en"
	}

	return inertia.Props{
		"section":      section,
		"locale":       locale,
		"translations": messages(locale),
		"workspaces":   workspaces,
		"permissions":  []string{},
		"isSuperAdmin": user.IsSuperAdmin,
		"data":         inertia.Props{},
	}, nil
}

func Overview(r *web.Request) *web.Response {
	return Show(r, "overview", models.PermissionWorkspaceRead)
}

func Providers(r *web.Request) *web.Response {
	return Show(r, "providers", models.PermissionConnectionsRead)
}

func OAuthApps(r *web.Request) *web.Response {
	return Show(r, "oauth-apps", models.PermissionOAuthAppsRead)
}

func Actions(r *web.Request) *web.Response {
	return Show(r, "actions", models.PermissionConnectionsRead)
}

func Runs(r *web.Request) *web.Response {
	return Show(r, "runs", models.PermissionRunsRead)

}

func Access(r *web.Request) *web.Response {
	return Show(r, "access", models.PermissionMembersRead)
}

func Resources(r *web.Request) *web.Response {
	return Show(r, "resources", models.PermissionFilesRead)
}

func Settings(r *web.Request) *web.Response {
	return Show(r, "settings", models.PermissionWorkspaceUpdate)
}

// Deployment shows deployment-level identity. SuperAdmin only (policy); it
// reads no Workspace data.
func Deployment(r *web.Request) *web.Response {
	if err := auth.Authorize(r, policies.ViewDeployment()); err != nil {
		return web.Fail(err)
	}
	base, err := consoleBase(r, "deployment")
	if err != nil {
		return web.Fail(err)
	}
	base["workspace"] = nil
	identity, err := model.Query[models.InstanceIdentity]().WhereEq("id", 1).First(r)
	switch {
	case err == nil:
		base["data"] = inertia.Props{"instanceIdentity": identity}
	case !db.IsNotFound(err):
		return web.Fail(err)
	}

	return inertia.Render("console/Console", base)
}

func sectionData(r *web.Request, section string, scope *WorkspaceScope, locale string) (inertia.Props, error) {
	workspace := scope.Access.Workspace
	switch section {
	case "overview":
		return overviewData(r, workspace.ID)
	case "providers":
		return providerData(r, workspace.ID)
	case "provider-detail":
		return providerDetailData(r, workspace.ID, r.PathValue("service"))
	case "oauth-apps":
		return oauthAppData(r, workspace.ID)
	case "actions":
		return actionData(r, workspace.ID)
	case "runs":
		return runData(r, workspace)
	case "access":
		return accessData(r, workspace.ID)
	case "resources":
		return resourceData(r, workspace.ID)
	case "settings":
		return settingsData(r, workspace)
	default:
		return inertia.Props{"locale": locale}, nil
	}
}

// settingsData returns the SaaS configuration this Workspace actually uses.
// Managed projects and OAuth sources are deployment singletons, so they are
// filtered through the Workspace's own hosted Connections instead of being
// dumped whole. Deployment-level identity lives on the Deployment page.
func settingsData(r *web.Request, workspace *models.Workspace) (inertia.Props, error) {
	hosted, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspace.ID)).
		WhereEq("source", models.ConnectionSourceSaas).
		OrderBy("id").
		Get(r)
	if err != nil {
		return nil, err
	}
	var managedProjectIDs, providerServices []string
	seenProject, seenService := map[string]bool{}, map[string]bool{}
	for _, connection := range hosted {
		if connection.ManagedProjectID != nil && !seenProject[*connection.ManagedProjectID] {
			seenProject[*connection.ManagedProjectID] = true
			managedProjectIDs = append(managedProjectIDs, *connection.ManagedProjectID)
		}
		if !seenService[connection.Provider] {
			seenService[connection.Provider] = true
			providerServices = append(providerServices, connection.Provider)
		}
	}

	managedProjects := []models.ManagedProject{}
	if len(managedProjectIDs) > 0 {
		managedProjects, err = model.Query[models.ManagedProject]().
			WhereIn("managed_project_id", managedProjectIDs).
			OrderBy("id").
			Get(r)
		if err != nil {
			return nil, err
		}
	}
	oauthSources := []models.OAuthSource{}
	if len(providerServices) > 0 {
		oauthSources, err = model.Query[models.OAuthSource]().
			WhereIn("service", providerServices).
			OrderBy("service").
			Get(r)
		if err != nil {
			return nil, err
		}
	}

	return inertia.Props{
		"managedProjects": managedProjects,
		"oauthSources":    oauthSources,
	}, nil
}

func overviewData(r *web.Request, workspaceID int64) (inertia.Props, error) {
	connections, err := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(workspaceID)).Count(r)
	if err != nil {
		return nil, err
	}
	runs, err := model.Query[models.Run]().Scope(models.RunForWorkspace(workspaceID)).Count(r)
	if err != nil {
		return nil, err
	}
	members, err := model.Query[models.WorkspaceMember]().Scope(models.WorkspaceMemberForWorkspace(workspaceID)).Count(r)
	if err != nil {
		return nil, err
	}
	cat := services.From(r).Catalog
	providers, actions := 0, 0
	if cat != nil {
		providers = len(cat.Providers())
		actions = len(cat.Actions())
	}

	return inertia.Props{"counts": inertia.Props{
		"connections": connections,
		"runs":        runs,
		"members":     members,
		"providers":   providers,
		"actions":     actions,
	}}, nil
}


func oauthAppData(r *web.Request, workspaceID int64) (inertia.Props, error) {
	providers, err := services.From(r).Connections.ListOAuthProviders(r, workspaceID)
	if err != nil {
		return nil, err
	}
	return inertia.Props{"oauthProviders": providers}, nil
}

func runData(r *web.Request, workspace *models.Workspace) (inertia.Props, error) {
	query := runsvc.ParseFilters(r.URL.Query())
	page, err := runsvc.ListForConsole(r, workspace, query)
	if err != nil {
		return nil, err
	}
	options, err := runsvc.ServiceOptions(r, workspace.ID)
	if err != nil {
		return nil, err
	}
	return inertia.Props{
		"runs":           page.Items,
		"nextCursor":     page.NextCursor,
		"filters":        query.Filters(),
		"serviceOptions": options,
	}, nil
}

func accessData(r *web.Request, workspaceID int64) (inertia.Props, error) {
	members, err := model.Query[models.WorkspaceMember]().
		Scope(models.WorkspaceMemberForWorkspace(workspaceID)).
		With("user", "role", "role.permissions").
		OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	memberViews := make([]memberView, 0, len(members))
	for _, m := range members {
		view := memberView{ID: m.ID, UserID: m.UserID, RoleID: m.RoleID, Permissions: []string{}}
		if m.User != nil {
			view.Email, view.Name = m.User.Email, m.User.Name
		}
		if m.Role != nil {
			view.RoleName = m.Role.Name
			for _, p := range m.Role.Permissions {
				view.Permissions = append(view.Permissions, p.Key)
			}
		}
		memberViews = append(memberViews, view)
	}

	roles, err := model.Query[models.Role]().Scope(models.ForWorkspace(workspaceID)).With("permissions").OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	roleViews := make([]roleView, 0, len(roles))
	for _, role := range roles {
		view := roleView{ID: role.ID, Name: role.Name, Description: role.Description, IsTemplate: role.IsTemplate, Permissions: []string{}}
		for _, p := range role.Permissions {
			view.Permissions = append(view.Permissions, p.Key)
		}
		roleViews = append(roleViews, view)
	}

	permissions, err := model.Query[models.Permission]().OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}

	policy, err := runtime.RuntimePolicyForWorkspace(r, workspaceID)
	if err != nil {
		return nil, err
	}
	tokens, err := runtime.TokenScopeViews(r, workspaceID)
	if err != nil {
		return nil, err
	}
	connections, err := runtime.ConnectionOptionViews(r, workspaceID)
	if err != nil {
		return nil, err
	}

	return inertia.Props{
		"members":           memberViews,
		"roles":             roleViews,
		"allPermissions":    permissions,
		"runtimePolicy":     runtime.PolicyRulesFromModel(policy),
		"deploymentPolicy":  runtime.PolicyRulesFromInput(runtime.DeploymentPolicyRules()),
		"runtimeTokens":     tokens,
		"policyProviders":   runtime.PolicyProviderViewsForWorkspace(r, services.From(r).Catalog, workspaceID),
		"policyConnections": connections,
	}, nil
}

func resourceData(r *web.Request, workspaceID int64) (inertia.Props, error) {
	files, err := model.Query[models.FileRecord]().Scope(models.FileForWorkspace(workspaceID)).OrderBy("id").Limit(100).Get(r)
	if err != nil {
		return nil, err
	}
	return inertia.Props{"files": files}, nil
}

// StoreMember adds a user to the current workspace with one of its roles.
func StoreMember(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionMembersManage, true)
	if failure != nil {
		return failure
	}
	form, err := r.Validate[memberForm]()
	if err != nil {
		return web.Fail(err)
	}

	workspaceID := scope.WorkspaceID()
	if !validRole(r, workspaceID, form.RoleID) {
		return web.Invalid("role_id", "Choose a role in this workspace.")
	}

	user, err := model.Query[models.User]().WhereEq("email", form.Email).First(r)
	if err != nil {
		if isNotFound(err) {
			return web.Invalid("email", "No user has that email address.")
		}
		return web.Fail(err)
	}
	exists, err := model.Query[models.WorkspaceMember]().
		Scope(models.WorkspaceMemberForWorkspace(workspaceID)).WhereEq("user_id", user.ID).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if exists {
		return web.Invalid("email", "That user is already a member.")
	}

	member := &models.WorkspaceMember{WorkspaceID: workspaceID, UserID: user.ID, RoleID: form.RoleID}
	if err := model.Create(r, member); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Member added.")

	return web.Redirect("/console/access")
}

// UpdateMemberRole changes one member's role inside the current workspace.
func UpdateMemberRole(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionMembersManage, true)
	if failure != nil {
		return failure
	}
	member, err := model.FromRoute[models.WorkspaceMember](r, "member")
	if err != nil {
		return web.Fail(err)
	}
	workspaceID := scope.WorkspaceID()
	if member.WorkspaceID != workspaceID {
		return web.Abort(404)
	}

	form, err := r.Validate[roleSelectionForm]()
	if err != nil {
		return web.Fail(err)
	}
	if !validRole(r, workspaceID, form.RoleID) {
		return web.Invalid("role_id", "Choose a role in this workspace.")
	}

	if err := model.Update(r, &member, db.Values{"role_id": form.RoleID}); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Role updated.")

	return web.Redirect("/console/access")
}

// StoreRole creates a workspace-local custom role with explicit permissions.
func StoreRole(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionRolesManage, true)
	if failure != nil {
		return failure
	}
	form, err := r.Validate[roleForm]()
	if err != nil {
		return web.Fail(err)
	}
	workspaceID := scope.WorkspaceID()
	if !validPermissions(r, form.Permissions) {
		return web.Invalid("permissions", "Choose known permissions.")
	}

	role := &models.Role{WorkspaceID: workspaceID, Name: form.Name}
	if err := model.Create(r, role); err != nil {
		return web.Fail(err)
	}
	if _, err := model.Sync(r, role, "permissions", form.Permissions); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Role created.")

	return web.Redirect("/console/access")
}

// UpdateRolePermissions replaces the permission set of a custom role.
func UpdateRolePermissions(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionRolesManage, true)
	if failure != nil {
		return failure
	}
	role, err := model.FromRoute[models.Role](r, "role")
	if err != nil {
		return web.Fail(err)
	}
	workspaceID := scope.WorkspaceID()
	if role.WorkspaceID != workspaceID {
		return web.Abort(404)
	}

	form, err := r.Validate[permissionForm]()
	if err != nil {
		return web.Fail(err)
	}
	if !validPermissions(r, form.Permissions) {
		return web.Invalid("permissions", "Choose known permissions.")
	}

	if _, err := model.Sync(r, &role, "permissions", form.Permissions); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Permissions updated.")

	return web.Redirect("/console/access")
}

// UpdateSettings stores the workspace timezone and optional locale preference.
func UpdateSettings(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionWorkspaceUpdate, true)
	if failure != nil {
		return failure
	}
	form, err := r.Validate[settingsForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := time.LoadLocation(form.Timezone); err != nil {
		return web.Invalid("timezone", "Choose a valid IANA timezone.")
	}
	if form.Locale != "" && form.Locale != "en" && form.Locale != "zh-TW" {
		return web.Invalid("locale", "Choose a supported locale.")
	}

	workspaceID := scope.WorkspaceID()
	workspace, err := model.Query[models.Workspace]().WhereEq("id", workspaceID).First(r)
	if err != nil {
		return web.Fail(err)
	}
	settings := map[string]string{}
	if workspace.Settings != nil {
		_ = json.Unmarshal([]byte(*workspace.Settings), &settings)
	}
	if form.Locale != "" {
		settings["locale"] = form.Locale
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return web.Fail(err)
	}
	value := string(encoded)

	if err := model.Update(r, &workspace, db.Values{
		"timezone": form.Timezone,
		"settings": value,
	}); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Workspace settings saved.")

	return web.Redirect("/console/settings")
}

// UpdateProviderPreference stores one Workspace's marketplace preference.
func UpdateProviderPreference(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionConnectionsWrite, true)
	if failure != nil {
		return failure
	}
	form, err := r.Validate[providerPreferenceForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, ok := services.From(r).Catalog.Provider(form.Service); !ok {
		return web.Abort(404)
	}
	if err := catalog.SetProviderPreference(r, scope.WorkspaceID(), form.Service, form.Enabled); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "status", "Provider preference saved.")

	return web.Redirect("/console/providers")
}

func validRole(r *web.Request, workspaceID, roleID int64) bool {
	if roleID == 0 {
		return false
	}
	count, err := model.Query[models.Role]().Scope(models.ForWorkspace(workspaceID)).WhereEq("id", roleID).Count(r)

	return err == nil && count == 1
}

func validPermissions(r *web.Request, ids []int64) bool {
	if len(ids) == 0 {
		return false
	}
	unique := make(map[int64]bool, len(ids))
	for _, id := range ids {
		unique[id] = true
	}
	wanted := make([]int64, 0, len(unique))
	for id := range unique {
		wanted = append(wanted, id)
	}
	count, err := model.Query[models.Permission]().WhereIn("id", wanted).Count(r)

	return err == nil && count == len(wanted)
}

func isNotFound(err error) bool {
	var notFound *db.NotFoundError
	return errors.As(err, &notFound)
}

func messages(locale string) map[string]string {
	all := map[string]string{
		"nav.overview":                           "Overview",
		"nav.providers":                          "Providers",
		"nav.oauthApps":                          "OAuth apps",
		"nav.actions":                            "Actions",
		"nav.runs":                               "Runs",
		"nav.access":                             "Access",
		"nav.resources":                          "Resources",
		"nav.settings":                           "Settings",
		"nav.deployment":                         "Deployment",
		"common.save":                            "Save",
		"common.empty":                           "Nothing here yet.",
		"common.create":                          "Create",
		"common.success":                         "Success",
		"common.failed":                          "Failed",
		"overview.title":                         "Overview",
		"providers.title":                        "Providers",
		"providers.views.discover":               "Discover",
		"providers.views.manage":                 "Manage",
		"providers.discovery.browseByTask":       "Browse by task",
		"providers.discovery.scenarios.ai.title": "AI",
		"providers.discovery.scenarios.crossBorderEcommerce.title": "Cross-border commerce",
		"providers.discovery.scenarios.investment.title":           "Investment",
		"providers.discovery.scenarios.communication.title":        "Communication",
		"providers.discovery.scenarios.productivity.title":         "Productivity",
		"providers.discovery.scenarios.marketing.title":            "Marketing",
		"providers.discovery.scenarios.dataStorage.title":          "Data & storage",
		"providers.discovery.scenarios.developer.title":            "Developer tools",
		"providers.searchPlaceholder":                              "Search providers",
		"providers.resultCountSuffix":                              "providers",
		"providers.resetFilters":                                   "Reset filters",
		"providers.statusFilterLabel":                              "Status filter",
		"providers.categoryFilterLabel":                            "Category filter",
		"providers.categories.all":                                 "All categories",
		"providers.showMore":                                       "Show more",
		"providers.configuredBadge":                                "Connected",
		"providers.noSetupBadge":                                   "No setup",
		"providers.oauthClientRequiredBadge":                       "OAuth app required",
		"providers.unconfiguredBadge":                              "Not connected",
		"providers.authLabels.apiKey":                              "API key",
		"providers.authLabels.oauth":                               "OAuth",
		"providers.authLabels.custom":                              "Custom credential",
		"providers.authLabels.noAuth":                              "No auth",
		"providers.backToProviders":                                "Back to providers",
		"providers.notFound":                                       "Provider not found in this workspace.",
		"providers.providerHomepage":                               "Provider homepage",
		"providers.connection":                                     "Connection",
		"providers.connectionDescriptions.noSetup":                 "No setup required for this provider.",
		"providers.connectionDescriptions.connected":               "Update or disconnect this connection.",
		"providers.connectionDescriptions.notConnected":            "Connect to use this provider.",
		"providers.connectionDescriptions.updateCredentials":       "Enter all credential fields again to rotate the stored secret.",
		"providers.savedConnections":                               "Saved connections",
		"providers.connectionName":                                 "Connection name",
		"providers.connectionNamePlaceholder":                      "default",
		"providers.connectionNameDescription":                      "Letters, digits, underscores or hyphens.",
		"providers.connectionNameErrors.required":                  "Connection name is required.",
		"providers.connectionNameErrors.invalid":                   "Use letters, digits, underscores or hyphens (max 64).",
		"providers.connectionNameErrors.duplicate":                 "A connection with this name already exists.",
		"providers.buttons.selected":                               "Selected",
		"providers.buttons.manageConnection":                       "Manage connection",
		"providers.buttons.cancel":                                 "Cancel",
		"providers.buttons.addConnection":                          "Add connection",
		"providers.buttons.clearSelection":                         "Clear selection",
		"providers.buttons.connectProvider":                        "Connect",
		"providers.buttons.saveConnection":                         "Save connection",
		"providers.buttons.disconnect":                             "Disconnect",
		"providers.buttons.configureOAuthClient":                   "Configure OAuth app",
		"providers.connectionMethod":                               "Authentication method",
		"providers.connectionMessages.configureOAuthFirst":         "Configure this provider’s OAuth app before connecting.",
		"providers.connectionMessages.noAuth":                      "No credential is needed.",
		"providers.connectionMessages.connectOAuth":                "You will be redirected to the provider to authorize access.",
		"providers.scopes":                                         "Scopes",
		"providers.noScopes":                                       "No scopes declared.",
		"providers.actions":                                        "Actions",
		"providers.noActions":                                      "No actions.",
		"oauthApps.title":                                          "OAuth apps",
		"oauthApps.configured":                                     "Configured",
		"oauthApps.notConfigured":                                  "Not configured",
		"oauthApps.secretStored":                                   " · secret stored",
		"oauthApps.missingFields":                                  "Missing fields",
		"oauthApps.callbackUrl":                                    "Callback URL",
		"oauthApps.clientId":                                       "Client ID",
		"oauthApps.clientSecret":                                   "Client secret",
		"oauthApps.secretPlaceholder":                              "Stored; leave blank to keep",
		"oauthApps.requestedScopes":                                "Requested scopes",
		"oauthApps.redirectUri":                                    "Redirect URI override",
		"oauthApps.delete":                                         "Delete",
		"actions.title":                                            "Actions",
		"actions.searchPlaceholder":                                "Search actions",
		"actions.provider":                                         "Provider",
		"actions.allProviders":                                     "All providers",
		"actions.clear":                                            "Clear filters",
		"actions.actionsCount":                                     "Actions ({count})",
		"actions.noActionsTitle":                                   "No actions found",
		"actions.noActionsDescription":                             "No actions match the current filters.",
		"actions.showing":                                          "{shown} of {total} shown",
		"actions.showMore":                                         "Show more",
		"actions.locallyExecutable":                                "Locally executable",
		"actions.catalogOnly":                                      "Catalog only",
		"actions.noAuth":                                           "No auth",
		"actions.needsCredential":                                  "Credential required",
		"actions.debugAction":                                      "Debug action",
		"actions.closeDebug":                                       "Close debug runner",
		"actions.requiredScopes":                                   "Required scopes",
		"actions.loadingDetails":                                   "Loading action details…",
		"actions.parameters":                                       "Parameters",
		"actions.noInputParameters":                                "No input parameters.",
		"actions.required":                                         "required",
		"actions.optional":                                         "optional",
		"actions.useFromClient":                                    "Use from a client",
		"actions.clientExampleHelp":                                "Examples use a Workspace Runtime Token.",
		"actions.connection":                                       "Connection",
		"actions.selectConnection":                                 "Select connection",
		"actions.connectionRequired":                               "Select a connection before running.",
		"actions.actionExamples":                                   "Action examples",
		"actions.copyExample":                                      "Copy {label}",
		"actions.copiedExample":                                    "Copied",
		"actions.input":                                            "Input (JSON)",
		"actions.run":                                              "Run",
		"actions.running":                                          "Running…",
		"actions.invalidInput":                                     "Input must be valid JSON.",
		"actions.actionNotFound":                                   "Action not found.",
		"actions.selectActionDescription":                          "Select an action to see its parameters and examples.",
		"actions.loadError":                                        "Could not load actions.",
		"actions.actionFailed":                                     "Action failed.",
		"runs.title":                                               "Runs",
		"runs.timezoneNote":                                        "Times are shown in the workspace timezone.",
		"runs.action":                                              "Action",
		"runs.actionPlaceholder":                                   "Filter by action ID",
		"runs.applyActionFilter":                                   "Apply action filter",
		"runs.service":                                             "Service",
		"runs.allServices":                                         "All services",
		"runs.caller":                                              "Caller",
		"runs.allCallers":                                          "All callers",
		"runs.status":                                              "Status",
		"runs.allStatuses":                                         "All statuses",
		"runs.noRunsTitle":                                         "No runs found",
		"runs.noRunsDescription":                                   "Try clearing or changing the filters.",
		"runs.table.timing":                                        "Timing",
		"runs.table.status":                                        "Status",
		"runs.table.action":                                        "Action",
		"runs.table.context":                                       "Context",
		"runs.table.input":                                         "Input",
		"runs.table.result":                                        "Result",
		"runs.copyExecutionId":                                     "Copy execution ID",
		"runs.copiedExecutionId":                                   "Execution ID copied",
		"runs.copyFailed":                                          "Could not copy execution ID.",
		"runs.policyAllowed":                                       "Policy allowed",
		"runs.policyBlocked":                                       "Policy blocked",
		"runs.runtimeToken":                                        "Token",
		"runs.expandResult":                                        "Expand result",
		"runs.collapseResult":                                      "Collapse result",
		"runs.loadMore":                                            "Load more",
		"runs.loadMoreFailed":                                      "Could not load runs.",
		"access.policy.sources.deployment policy":                  "Deployment constraint",
		"access.policy.sources.workspace policy":                   "Workspace policy",
		"access.policy.sources.runtime token":                      "Runtime token policy",
		"access.title":                                             "Access",
		"resources.title":                                          "Resources",
		"settings.title":                                           "Workspace settings",
		"settings.timezone":                                        "Timezone",
		"settings.locale":                                          "Language",
		"settings.suggestion":                                      "Browser suggestions",
		"settings.adopt":                                           "Use suggestion",
		"settings.managedProjects":                                 "Managed projects",
		"settings.oauthSources":                                    "OAuth sources",
		"deployment.title":                                         "Deployment",
		"deployment.instanceIdentity":                              "Deployment identity",
		"deployment.description":                                   "Deployment-level data shared by every Workspace; shown only to platform SuperAdmins.",
		"members.title":                                            "Members",
		"roles.title":                                              "Roles",
		"member.email":                                             "Email",
		"member.role":                                              "Role",
		"role.name":                                                "Role name",
		"role.permissions":                                         "Permissions",
		"workspace.none":                                           "You do not belong to a workspace yet.",
	}
	if locale != "zh-TW" {
		return all
	}
	all["nav.overview"] = "總覽"
	all["nav.providers"] = "服務提供者"
	all["nav.oauthApps"] = "OAuth 應用程式"
	all["nav.actions"] = "動作"
	all["nav.runs"] = "執行紀錄"
	all["nav.access"] = "成員與權限"
	all["nav.resources"] = "資源"
	all["nav.settings"] = "設定"
	all["nav.deployment"] = "部署"
	all["common.save"] = "儲存"
	all["common.empty"] = "尚無資料。"
	all["common.create"] = "建立"
	all["common.success"] = "成功"
	all["common.failed"] = "失敗"
	all["overview.title"] = "總覽"
	all["providers.title"] = "服務提供者"
	all["providers.views.discover"] = "探索"
	all["providers.views.manage"] = "管理"
	all["providers.discovery.browseByTask"] = "依任務瀏覽"
	all["providers.discovery.scenarios.ai.title"] = "AI"
	all["providers.discovery.scenarios.crossBorderEcommerce.title"] = "跨境電商"
	all["providers.discovery.scenarios.investment.title"] = "投資理財"
	all["providers.discovery.scenarios.communication.title"] = "溝通協作"
	all["providers.discovery.scenarios.productivity.title"] = "生產力"
	all["providers.discovery.scenarios.marketing.title"] = "行銷"
	all["providers.discovery.scenarios.dataStorage.title"] = "資料與儲存"
	all["providers.discovery.scenarios.developer.title"] = "開發工具"
	all["providers.searchPlaceholder"] = "搜尋服務提供者"
	all["providers.resultCountSuffix"] = "個提供者"
	all["providers.resetFilters"] = "重設篩選"
	all["providers.statusFilterLabel"] = "狀態篩選"
	all["providers.categoryFilterLabel"] = "分類篩選"
	all["providers.categories.all"] = "所有分類"
	all["providers.showMore"] = "顯示更多"
	all["providers.configuredBadge"] = "已連線"
	all["providers.noSetupBadge"] = "免設定"
	all["providers.oauthClientRequiredBadge"] = "需設定 OAuth App"
	all["providers.unconfiguredBadge"] = "未連線"
	all["providers.authLabels.apiKey"] = "API 金鑰"
	all["providers.authLabels.oauth"] = "OAuth"
	all["providers.authLabels.custom"] = "自訂憑證"
	all["providers.authLabels.noAuth"] = "免驗證"
	all["providers.backToProviders"] = "返回服務提供者"
	all["providers.notFound"] = "此工作區找不到該服務提供者。"
	all["providers.providerHomepage"] = "提供者官網"
	all["providers.connection"] = "連線"
	all["providers.connectionDescriptions.noSetup"] = "此提供者不需要設定。"
	all["providers.connectionDescriptions.connected"] = "更新或中斷此連線。"
	all["providers.connectionDescriptions.notConnected"] = "連線後即可使用此提供者。"
	all["providers.connectionDescriptions.updateCredentials"] = "請重新填寫所有憑證欄位以輪替密鑰。"
	all["providers.savedConnections"] = "已儲存的連線"
	all["providers.connectionName"] = "連線名稱"
	all["providers.connectionNamePlaceholder"] = "default"
	all["providers.connectionNameDescription"] = "可使用字母、數字、底線或連字號。"
	all["providers.connectionNameErrors.required"] = "請填寫連線名稱。"
	all["providers.connectionNameErrors.invalid"] = "請使用字母、數字、底線或連字號（最多 64 字）。"
	all["providers.connectionNameErrors.duplicate"] = "已有相同名稱的連線。"
	all["providers.buttons.selected"] = "已選取"
	all["providers.buttons.manageConnection"] = "管理連線"
	all["providers.buttons.cancel"] = "取消"
	all["providers.buttons.addConnection"] = "新增連線"
	all["providers.buttons.clearSelection"] = "清除選取"
	all["providers.buttons.connectProvider"] = "連線"
	all["providers.buttons.saveConnection"] = "儲存連線"
	all["providers.buttons.disconnect"] = "中斷連線"
	all["providers.buttons.configureOAuthClient"] = "設定 OAuth App"
	all["providers.connectionMethod"] = "驗證方式"
	all["providers.connectionMessages.configureOAuthFirst"] = "連線前請先設定此提供者的 OAuth App。"
	all["providers.connectionMessages.noAuth"] = "不需要憑證。"
	all["providers.connectionMessages.connectOAuth"] = "將導向提供者以授權存取。"
	all["providers.scopes"] = "Scopes"
	all["providers.noScopes"] = "未宣告 scopes。"
	all["providers.actions"] = "動作"
	all["providers.noActions"] = "無動作。"
	all["oauthApps.title"] = "OAuth 應用程式"
	all["oauthApps.configured"] = "已設定"
	all["oauthApps.notConfigured"] = "未設定"
	all["oauthApps.secretStored"] = " · 密鑰已儲存"
	all["oauthApps.missingFields"] = "缺少欄位"
	all["oauthApps.callbackUrl"] = "回呼 URL"
	all["oauthApps.clientId"] = "Client ID"
	all["oauthApps.clientSecret"] = "Client Secret"
	all["oauthApps.secretPlaceholder"] = "已儲存；留空則保留"
	all["oauthApps.requestedScopes"] = "要求的 scopes"
	all["oauthApps.redirectUri"] = "Redirect URI 覆寫"
	all["oauthApps.delete"] = "刪除"
	all["actions.title"] = "動作"
	all["actions.searchPlaceholder"] = "搜尋動作"
	all["actions.provider"] = "Provider"
	all["actions.allProviders"] = "所有 Provider"
	all["actions.clear"] = "清除篩選"
	all["actions.actionsCount"] = "動作（{count}）"
	all["actions.noActionsTitle"] = "查無動作"
	all["actions.noActionsDescription"] = "沒有符合目前篩選條件的動作。"
	all["actions.showing"] = "已顯示 {shown} / {total}"
	all["actions.showMore"] = "顯示更多"
	all["actions.locallyExecutable"] = "可在本機執行"
	all["actions.catalogOnly"] = "僅catalog"
	all["actions.noAuth"] = "無需憑證"
	all["actions.needsCredential"] = "需要憑證"
	all["actions.debugAction"] = "測試執行動作"
	all["actions.closeDebug"] = "關閉測試執行"
	all["actions.requiredScopes"] = "必要 scopes"
	all["actions.loadingDetails"] = "載入動作詳情…"
	all["actions.parameters"] = "參數"
	all["actions.noInputParameters"] = "無輸入參數。"
	all["actions.required"] = "必填"
	all["actions.optional"] = "選填"
	all["actions.useFromClient"] = "從用戶端呼叫"
	all["actions.clientExampleHelp"] = "範例使用 Workspace Runtime Token。"
	all["actions.connection"] = "連線"
	all["actions.selectConnection"] = "選擇連線"
	all["actions.connectionRequired"] = "執行前請先選擇連線。"
	all["actions.actionExamples"] = "動作範例"
	all["actions.copyExample"] = "複製 {label}"
	all["actions.copiedExample"] = "已複製"
	all["actions.input"] = "輸入（JSON）"
	all["actions.run"] = "執行"
	all["actions.running"] = "執行中…"
	all["actions.invalidInput"] = "輸入須為有效的 JSON。"
	all["actions.actionNotFound"] = "找不到此動作。"
	all["actions.selectActionDescription"] = "選擇動作以查看參數與範例。"
	all["actions.loadError"] = "無法載入動作清單。"
	all["actions.actionFailed"] = "動作執行失敗。"
	all["runs.title"] = "執行紀錄"
	all["runs.timezoneNote"] = "時間以工作區時區顯示。"
	all["runs.action"] = "動作 ID"
	all["runs.actionPlaceholder"] = "篩選動作 ID"
	all["runs.applyActionFilter"] = "套用動作篩選"
	all["runs.service"] = "服務"
	all["runs.allServices"] = "所有服務"
	all["runs.caller"] = "呼叫來源"
	all["runs.allCallers"] = "所有呼叫來源"
	all["runs.status"] = "狀態"
	all["runs.allStatuses"] = "所有狀態"
	all["runs.noRunsTitle"] = "查無執行紀錄"
	all["runs.noRunsDescription"] = "試著清除或調整篩選條件。"
	all["runs.table.timing"] = "時間"
	all["runs.table.status"] = "狀態"
	all["runs.table.action"] = "動作"
	all["runs.table.context"] = "脈絡"
	all["runs.table.input"] = "輸入"
	all["runs.table.result"] = "結果"
	all["runs.copyExecutionId"] = "複製 Execution ID"
	all["runs.copiedExecutionId"] = "已複製 Execution ID"
	all["runs.copyFailed"] = "無法複製 Execution ID。"
	all["runs.policyAllowed"] = "政策允許"
	all["runs.policyBlocked"] = "政策封鎖"
	all["runs.runtimeToken"] = "Token"
	all["runs.expandResult"] = "展開結果"
	all["runs.collapseResult"] = "收合結果"
	all["runs.loadMore"] = "載入更多"
	all["runs.loadMoreFailed"] = "無法載入執行紀錄。"
	all["access.policy.sources.deployment policy"] = "部署限制"
	all["access.policy.sources.workspace policy"] = "工作區政策"
	all["access.policy.sources.runtime token"] = "Token 政策"
	all["access.title"] = "成員與權限"
	all["resources.title"] = "資源"
	all["settings.title"] = "工作區設定"
	all["settings.timezone"] = "時區"
	all["settings.locale"] = "語言"
	all["settings.suggestion"] = "瀏覽器建議值"
	all["settings.adopt"] = "採用建議值"
	all["settings.managedProjects"] = "託管專案"
	all["settings.oauthSources"] = "OAuth 來源"
	all["deployment.title"] = "部署"
	all["deployment.instanceIdentity"] = "部署身分"
	all["deployment.description"] = "所有工作區共用的部署層級資料，僅平台 SuperAdmin 可見。"
	all["members.title"] = "成員"
	all["roles.title"] = "角色"
	all["member.email"] = "電子郵件"
	all["member.role"] = "角色"
	all["role.name"] = "角色名稱"
	all["role.permissions"] = "權限"
	all["workspace.none"] = "你尚未加入任何工作區。"

	return all
}
