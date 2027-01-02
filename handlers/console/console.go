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
	svc := services.From(r)
	runtimeReady := svc != nil && svc.Catalog != nil && len(svc.Catalog.Providers()) > 0

	return inertia.Props{
		"section":      section,
		"locale":       locale,
		"translations": messages(locale),
		"workspaces":   workspaces,
		"permissions":  []string{},
		"isSuperAdmin": user.IsSuperAdmin,
		"runtimeReady": runtimeReady,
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
		return overviewData(r, workspace)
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
		"shell.primaryNav":                       "Console sections",
		"shell.settings":                         "Settings",
		"shell.settingsDescription":              "Manage language, appearance, and runtime.",
		"shell.language":                         "Language",
		"shell.language.en":                      "English",
		"shell.language.zh-TW":                   "繁體中文",
		"shell.theme":                            "Theme",
		"shell.themeMode.auto":                   "Auto",
		"shell.themeMode.light":                  "Light",
		"shell.themeMode.dark":                   "Dark",
		"shell.runtimeReady":                     "Runtime ready",
		"shell.apiUnavailable":                   "Runtime unavailable",
		"shell.logout":                           "Log out",
		"shell.close":                            "Close",
		"shell.oauthCompleted":                   "Connected {service}.",
		"common.save":                            "Save",
		"common.empty":                           "Nothing here yet.",
		"common.create":                          "Create",
		"common.success":                         "Success",
		"common.failed":                          "Failed",
		"common.refresh":                         "Refresh",
		"overview.title":                         "Overview",
		"overview.callCountOne":                  "{count} call",
		"overview.callCountMany":                 "{count} calls",
		"overview.runtimeReady":                  "Runtime ready",
		"overview.connectedProviders":            "{count} connected providers",
		"overview.capabilityStatus":              "Capability Status",
		"overview.metrics.providers":             "Providers",
		"overview.metrics.executable":            "Executable",
		"overview.metrics.runHealth":             "Run Health",
		"overview.availableServices":             "Available services",
		"overview.localActions":                  "Local actions",
		"overview.recentFailuresMeta":            "Recent failures",
		"overview.ready":                         "Ready",
		"overview.unavailable":                   "Unavailable",
		"overview.needsAttention":                "Needs attention",
		"overview.callTrend":                     "Tool Call Trend",
		"overview.callTrendLegend":               "Services",
		"overview.noCallTrendTitle":              "No call trend yet",
		"overview.noCallTrendDescription":        "Run an action to see daily service call volume.",
		"overview.recentCalls":                   "Recent Calls",
		"overview.viewRuns":                      "View",
		"overview.noRecentCallsTitle":            "No recent calls",
		"overview.noRecentCallsDescription":      "Run an action to see provider call counts.",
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
		"oauthApps.description":                                    "Manage the OAuth app used by default for each provider.",
		"oauthApps.searchPlaceholder":                              "Search providers",
		"oauthApps.edit":                                           "Edit",
		"oauthApps.configure":                                      "Configure",
		"oauthApps.emptyDescription":                               "No OAuth providers available.",
		"oauthApps.noResultsDescription":                           "No providers match your search.",
		"oauthApps.editDialogTitle":                                "Edit {name} OAuth App",
		"oauthApps.configureDialogTitle":                           "Configure {name} OAuth App",
		"oauthApps.setupTitle":                                     "Create the OAuth app",
		"oauthApps.setupDocsLink":                                  "Open {name} developer portal",
		"oauthApps.storedSecretHint":                               "Leave blank to keep the saved secret.",
		"oauthApps.clearSecret":                                    "Clear saved {name} when saving",
		"oauthApps.update":                                         "Update",
		"oauthApps.cancel":                                         "Cancel",
		"oauthApps.reset":                                          "Reset",
		"oauthApps.saving":                                         "Saving OAuth app…",
		"oauthApps.failed":                                         "Could not save the OAuth app.",
		"oauthApps.close":                                          "Close",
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
		"resources.files.title":                                    "Stored files",
		"resources.onboarding.eyebrow":                             "Your gateway is ready. Connect a client.",
		"resources.onboarding.title":                               "Bring your gateway to your apps and agents",
		"resources.onboarding.description":                         "Choose how you want to use this self-hosted gateway. Start with one action, then explore the services you have connected.",
		"resources.onboarding.stepAddress":                         "Confirm the gateway address",
		"resources.onboarding.stepClient":                          "Choose a client",
		"resources.onboarding.stepAction":                          "Run your first action",
		"resources.onboarding.prepare":                             "Confirm your connection details",
		"resources.onboarding.prepareHelp":                         "Set the address once. Every example below uses your gateway.",
		"resources.onboarding.gatewayUrl":                          "Your gateway base URL",
		"resources.onboarding.gatewayHelp":                         "Use an address reachable from the client. Do not append /v1 or /mcp.",
		"resources.onboarding.urlError":                            "Enter a full HTTP or HTTPS URL without credentials, query parameters, or a fragment.",
		"resources.onboarding.authLabel":                           "Runtime authentication",
		"resources.onboarding.tokenAuth":                           "Use a Runtime Token",
		"resources.onboarding.noAuth":                              "Authentication is off",
		"resources.onboarding.tokenHelp":                           "Create a token, then replace <RUNTIME_TOKEN> in the examples. Tokens are never stored on this page.",
		"resources.onboarding.createToken":                         "Create a Runtime Token",
		"resources.onboarding.tokenDifferenceTitle":                "Which key do I need?",
		"resources.onboarding.tokenDifference":                     "A Runtime Token authorizes clients to call your gateway. An OOMOL Key enables hosted services inside the gateway. Provider credentials stay on the gateway.",
		"resources.onboarding.localhostHelp":                       "localhost refers to the client’s own device. Use your server address when the gateway runs on another machine.",
		"resources.onboarding.clientTitle":                         "Choose how you will use the gateway",
		"resources.onboarding.clientHelp":                          "All three clients discover and execute the same actions. Pick the workflow that fits your client.",
		"resources.onboarding.mcpAudience":                         "Agent clients",
		"resources.onboarding.cliAudience":                         "Terminal and scripts",
		"resources.onboarding.sdkAudience":                         "Application code",
		"resources.onboarding.mcpTitle":                            "Give your agent access to the gateway",
		"resources.onboarding.mcpHelp":                             "Use an MCP client that supports remote HTTP servers and Authorization headers.",
		"resources.onboarding.mcpConfigure":                        "Copy the configuration into your client’s MCP server settings. Replace the token placeholder if authentication is enabled.",
		"resources.onboarding.mcpDiscover":                         "Ask the agent to use search_actions, then get_action_guide to inspect the selected action.",
		"resources.onboarding.mcpExecute":                          "Try execute_action with the arguments shown on the right. list_connections helps select an account.",
		"resources.onboarding.cliTitle":                            "Run actions from your terminal",
		"resources.onboarding.cliHelp":                             "oo connector sends requests to your own gateway. You do not need to sign in to OOMOL for these commands.",
		"resources.onboarding.cliInstall":                          "Install oo on the machine that will run your commands.",
		"resources.onboarding.cliConfigure":                        "Set the gateway environment variables in the same terminal. They take precedence over saved connections and hosted keys.",
		"resources.onboarding.cliExecute":                          "Search for an action, read its schema, and run it with JSON input.",
		"resources.onboarding.sdkTitle":                            "Call actions from your application",
		"resources.onboarding.sdkHelp":                             "Use OpenConnector for a self-hosted gateway. It is a thin client; credentials and provider requests stay on the gateway.",
		"resources.onboarding.sdkInstall":                          "Install the SDK in your Node.js or TypeScript project.",
		"resources.onboarding.sdkConfigure":                        "If authentication is enabled, set OO_CONNECTOR_TOKEN in your application environment.",
		"resources.onboarding.sdkExecute":                          "Inspect the catalog and execute the same action from code.",
		"resources.onboarding.fullGuide":                           "Read the complete guide",
		"resources.onboarding.platform":                            "Client operating system",
		"resources.onboarding.install":                             "Install the client",
		"resources.onboarding.configure":                           "Connect to your gateway",
		"resources.onboarding.firstAction":                         "Try hackernews.get_top_stories",
		"resources.onboarding.copy":                                "Copy code",
		"resources.onboarding.copied":                              "Code copied",
		"resources.onboarding.tokenEnv":                            "Runtime Token in your application environment",
		"resources.onboarding.runExample":                          "Run the example",
		"resources.onboarding.sdkRunHelp":                          "Save the code above as client.mjs, then run it from the same terminal.",
		"resources.onboarding.nextTitle":                           "Ready for your own workflow?",
		"resources.onboarding.nextHelp":                            "Hacker News needs no provider credentials. Next, choose one of your connected services. Every action has CLI and SDK examples.",
		"resources.onboarding.browseActions":                       "Explore actions",
		"resources.onboarding.actionDetails":                       "View this action",
		"resources.onboarding.moreTitle":                           "Protocol references",
		"resources.apiReference.title":                             "API Reference",
		"resources.apiReference.description":                       "Browse the runtime routes and examples.",
		"resources.openapi.title":                                  "OpenAPI JSON",
		"resources.openapi.description":                            "Use the generated spec from scripts or tool importers.",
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
	all["shell.primaryNav"] = "Console 導覽"
	all["shell.settings"] = "設定"
	all["shell.settingsDescription"] = "管理語言、外觀與執行環境。"
	all["shell.language"] = "語言"
	all["shell.language.en"] = "English"
	all["shell.language.zh-TW"] = "繁體中文"
	all["shell.theme"] = "主題"
	all["shell.themeMode.auto"] = "自動"
	all["shell.themeMode.light"] = "淺色"
	all["shell.themeMode.dark"] = "深色"
	all["shell.runtimeReady"] = "執行環境就緒"
	all["shell.apiUnavailable"] = "執行環境無法使用"
	all["shell.logout"] = "登出"
	all["shell.close"] = "關閉"
	all["shell.oauthCompleted"] = "已連線 {service}。"
	all["nav.deployment"] = "部署"
	all["common.save"] = "儲存"
	all["common.empty"] = "尚無資料。"
	all["common.create"] = "建立"
	all["common.success"] = "成功"
	all["common.failed"] = "失敗"
	all["common.refresh"] = "重新整理"
	all["overview.title"] = "總覽"
	all["overview.callCountOne"] = "{count} 次呼叫"
	all["overview.callCountMany"] = "{count} 次呼叫"
	all["overview.runtimeReady"] = "執行階段已就緒"
	all["overview.connectedProviders"] = "已連線 {count} 個服務提供者"
	all["overview.capabilityStatus"] = "功能狀態"
	all["overview.metrics.providers"] = "服務提供者"
	all["overview.metrics.executable"] = "可執行"
	all["overview.metrics.runHealth"] = "執行健康情形"
	all["overview.availableServices"] = "可用服務"
	all["overview.localActions"] = "本機動作"
	all["overview.recentFailuresMeta"] = "近期失敗"
	all["overview.ready"] = "就緒"
	all["overview.unavailable"] = "無法使用"
	all["overview.needsAttention"] = "需要注意"
	all["overview.callTrend"] = "工具呼叫趨勢"
	all["overview.callTrendLegend"] = "服務"
	all["overview.noCallTrendTitle"] = "尚無呼叫趨勢"
	all["overview.noCallTrendDescription"] = "執行一個動作以查看每日服務呼叫量。"
	all["overview.recentCalls"] = "近期呼叫"
	all["overview.viewRuns"] = "檢視"
	all["overview.noRecentCallsTitle"] = "沒有近期呼叫"
	all["overview.noRecentCallsDescription"] = "執行一個動作以查看服務提供者的呼叫次數。"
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
	all["oauthApps.description"] = "管理各 Provider 預設使用的 OAuth 應用程式。"
	all["oauthApps.searchPlaceholder"] = "搜尋 Provider"
	all["oauthApps.edit"] = "編輯"
	all["oauthApps.configure"] = "設定"
	all["oauthApps.emptyDescription"] = "沒有可用的 OAuth Provider。"
	all["oauthApps.noResultsDescription"] = "沒有符合搜尋條件的 Provider。"
	all["oauthApps.editDialogTitle"] = "編輯 {name} OAuth 應用程式"
	all["oauthApps.configureDialogTitle"] = "設定 {name} OAuth 應用程式"
	all["oauthApps.setupTitle"] = "建立 OAuth 應用程式"
	all["oauthApps.setupDocsLink"] = "開啟 {name} 開發者文件"
	all["oauthApps.storedSecretHint"] = "留空則保留已儲存的密鑰。"
	all["oauthApps.clearSecret"] = "儲存時清除已儲存的 {name}"
	all["oauthApps.update"] = "更新"
	all["oauthApps.cancel"] = "取消"
	all["oauthApps.reset"] = "重設"
	all["oauthApps.saving"] = "正在儲存 OAuth 應用程式…"
	all["oauthApps.failed"] = "無法儲存 OAuth 應用程式。"
	all["oauthApps.close"] = "關閉"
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
	all["resources.files.title"] = "已儲存檔案"
	all["resources.onboarding.eyebrow"] = "網關已部署，接下來連接你的客戶端"
	all["resources.onboarding.title"] = "讓應用與 Agent 使用你的網關"
	all["resources.onboarding.description"] = "選擇適合你的接入方式，先成功執行一個動作，再使用已連接的服務。"
	all["resources.onboarding.stepAddress"] = "確認網關地址"
	all["resources.onboarding.stepClient"] = "選擇接入方式"
	all["resources.onboarding.stepAction"] = "呼叫第一個動作"
	all["resources.onboarding.prepare"] = "確認連接資訊"
	all["resources.onboarding.prepareHelp"] = "填寫一次網關地址，下方所有範例都會同步更新。"
	all["resources.onboarding.gatewayUrl"] = "你的網關 Base URL"
	all["resources.onboarding.gatewayHelp"] = "填寫客戶端可存取的地址，不要加上 /v1 或 /mcp。"
	all["resources.onboarding.urlError"] = "請輸入完整的 HTTP 或 HTTPS 地址，不包含帳號密碼、查詢參數或片段。"
	all["resources.onboarding.authLabel"] = "執行階段驗證"
	all["resources.onboarding.tokenAuth"] = "使用 Runtime Token"
	all["resources.onboarding.noAuth"] = "尚未啟用驗證"
	all["resources.onboarding.tokenHelp"] = "建立 Token 後，替換程式碼中的 <RUNTIME_TOKEN>。此頁面不會儲存 Token。"
	all["resources.onboarding.createToken"] = "建立 Runtime Token"
	all["resources.onboarding.tokenDifferenceTitle"] = "這裡應該使用哪一種 Key？"
	all["resources.onboarding.tokenDifference"] = "Runtime Token 用於存取你部署的網關；OOMOL Key 用於啟用網關裡的託管服務。服務提供者的憑證保存在網關內。"
	all["resources.onboarding.localhostHelp"] = "localhost 指的是執行客戶端的裝置。如果網關在另一台伺服器上，請填寫該伺服器的存取地址。"
	all["resources.onboarding.clientTitle"] = "選擇你使用網關的方式"
	all["resources.onboarding.clientHelp"] = "三種方式都能探索和呼叫同一批動作，選擇適合你的客戶端即可。"
	all["resources.onboarding.mcpAudience"] = "Agent 客戶端"
	all["resources.onboarding.cliAudience"] = "終端與指令碼"
	all["resources.onboarding.sdkAudience"] = "應用程式碼"
	all["resources.onboarding.mcpTitle"] = "讓 Agent 呼叫網關裡的能力"
	all["resources.onboarding.mcpHelp"] = "適用於支援遠端 HTTP 服務和 Authorization 請求標頭的 MCP 客戶端。"
	all["resources.onboarding.mcpConfigure"] = "將設定複製到客戶端的 MCP 服務設定中。啟用驗證時，替換 Token 預留值。"
	all["resources.onboarding.mcpDiscover"] = "讓 Agent 先使用 search_actions 尋找能力，再用 get_action_guide 了解操作參數。"
	all["resources.onboarding.mcpExecute"] = "使用右側參數呼叫 execute_action。需要選擇帳號時，可先呼叫 list_connections。"
	all["resources.onboarding.cliTitle"] = "在終端裡呼叫動作"
	all["resources.onboarding.cliHelp"] = "oo connector 會向你自己的網關發出請求，這些命令不需要登入 OOMOL 帳號。"
	all["resources.onboarding.cliInstall"] = "在準備執行命令的裝置上安裝 oo。"
	all["resources.onboarding.cliConfigure"] = "在同一個終端設定網關環境變數。這些變數優先於已儲存的連接和託管 Key。"
	all["resources.onboarding.cliExecute"] = "搜尋動作，查看參數 Schema，再傳入 JSON 執行。"
	all["resources.onboarding.sdkTitle"] = "從你的應用程式碼接入"
	all["resources.onboarding.sdkHelp"] = "自部署網關使用 OpenConnector。SDK 負責請求，服務提供者的憑證和執行邏輯由網關管理。"
	all["resources.onboarding.sdkInstall"] = "在 Node.js 或 TypeScript 專案裡安裝 SDK。"
	all["resources.onboarding.sdkConfigure"] = "啟用驗證時，在應用執行環境設定 OO_CONNECTOR_TOKEN。"
	all["resources.onboarding.sdkExecute"] = "讀取目錄，再從程式碼呼叫同一個動作。"
	all["resources.onboarding.fullGuide"] = "查看完整教學"
	all["resources.onboarding.platform"] = "客戶端作業系統"
	all["resources.onboarding.install"] = "安裝客戶端"
	all["resources.onboarding.configure"] = "連接你的網關"
	all["resources.onboarding.firstAction"] = "試用 hackernews.get_top_stories"
	all["resources.onboarding.copy"] = "複製程式碼"
	all["resources.onboarding.copied"] = "程式碼已複製"
	all["resources.onboarding.tokenEnv"] = "設定應用環境的 Runtime Token"
	all["resources.onboarding.runExample"] = "執行範例"
	all["resources.onboarding.sdkRunHelp"] = "將上面的程式碼儲存為 client.mjs，再於同一個終端執行。"
	all["resources.onboarding.nextTitle"] = "接下來，用於你的業務流程"
	all["resources.onboarding.nextHelp"] = "Hacker News 不需要服務提供者的憑證。成功執行後，可選擇已連接的服務；每個動作都有 CLI 和 SDK 範例。"
	all["resources.onboarding.browseActions"] = "探索動作"
	all["resources.onboarding.actionDetails"] = "查看這個動作"
	all["resources.onboarding.moreTitle"] = "通訊協定與介面參考"
	all["resources.apiReference.title"] = "API 參考文件"
	all["resources.apiReference.description"] = "瀏覽執行階段路由與範例。"
	all["resources.openapi.title"] = "OpenAPI JSON"
	all["resources.openapi.description"] = "在指令碼或工具匯入器中使用產生的規格。"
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
