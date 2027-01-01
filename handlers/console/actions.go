package console

import (
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/contract"
	runtimesvc "app/services/runtime"
)

// consoleActionLimit is both the default page size and the maximum page size.
const consoleActionLimit = 120

type actionExecution struct {
	LocallyExecutable bool `json:"locallyExecutable"`
	NoAuthRunnable    bool `json:"noAuthRunnable"`
}

type consoleActionSummary struct {
	ID                  string          `json:"id"`
	Service             string          `json:"service"`
	ProviderName        string          `json:"providerName"`
	Name                string          `json:"name"`
	Description         string          `json:"description"`
	OperationType       string          `json:"operationType"`
	RequiredScopes      []string        `json:"requiredScopes"`
	ProviderPermissions []string        `json:"providerPermissions"`
	Execution           actionExecution `json:"execution"`
}

type consoleServiceOption struct {
	Service     string `json:"service"`
	DisplayName string `json:"displayName"`
	Count       int    `json:"count"`
}

type consoleActionConnection struct {
	ID       int64                     `json:"id"`
	Provider string                    `json:"provider"`
	Name     string                    `json:"name"`
	AuthType models.ConnectionAuthType `json:"authType"`
	Status   models.ConnectionStatus   `json:"status"`
}

type actionFilters struct {
	Q       string `json:"q"`
	Service string `json:"service"`
	Page    int    `json:"page"`
	Limit   int    `json:"limit"`
}

type consoleActionPage struct {
	Actions        []consoleActionSummary    `json:"actions"`
	ServiceOptions []consoleServiceOption    `json:"serviceOptions"`
	Connections    []consoleActionConnection `json:"connections"`
	Filters        actionFilters             `json:"filters"`
	Total          int                       `json:"total"`
	HasMore        bool                      `json:"hasMore"`
}

// ActionsIndex serves GET /api/console/actions for the signed-in Console
// session. It shares search, provider filtering and paging with the Inertia
// /console/actions page while resolving the Workspace from the session.
func ActionsIndex(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionConnectionsRead, true)
	if failure != nil {
		return failure
	}
	return web.JSON(buildConsoleActionPage(r, scope.WorkspaceID()))
}

func actionData(r *web.Request, workspaceID int64) (inertia.Props, error) {
	page := buildConsoleActionPage(r, workspaceID)
	return inertia.Props{
		"actions":        page.Actions,
		"serviceOptions": page.ServiceOptions,
		"connections":    page.Connections,
		"filters":        page.Filters,
		"total":          page.Total,
		"hasMore":        page.HasMore,
	}, nil
}

func buildConsoleActionPage(r *web.Request, workspaceID int64) consoleActionPage {
	query := r.URL.Query()
	filters := actionFilters{
		Q:       strings.TrimSpace(query.Get("q")),
		Service: strings.TrimSpace(query.Get("service")),
		Page:    1,
		Limit:   consoleActionLimit,
	}
	if runes := []rune(filters.Q); len(runes) > 256 {
		filters.Q = string(runes[:256])
	}
	if raw := query.Get("page"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			filters.Page = parsed
		}
	}
	if raw := query.Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			filters.Limit = parsed
			if filters.Limit > consoleActionLimit {
				filters.Limit = consoleActionLimit
			}
		}
	}

	page := consoleActionPage{
		Actions:        []consoleActionSummary{},
		ServiceOptions: []consoleServiceOption{},
		Connections:    consoleActionConnections(r, workspaceID),
		Filters:        filters,
	}
	cat := services.From(r).Catalog
	if cat == nil {
		return page
	}
	enabled := cat.EnabledProviders(r, workspaceID)
	needle := strings.ToLower(filters.Q)
	matches := make([]consoleActionSummary, 0)
	for _, provider := range cat.Providers() {
		if !enabled[provider.Service] {
			continue
		}
		page.ServiceOptions = append(page.ServiceOptions, consoleServiceOption{
			Service:     provider.Service,
			DisplayName: provider.DisplayName,
			Count:       len(provider.Actions),
		})
		if filters.Service != "" && filters.Service != provider.Service {
			continue
		}
		execution := actionExecutionFor(provider)
		for _, action := range provider.Actions {
			summary := consoleActionSummary{
				ID:                  action.ID,
				Service:             action.Service,
				ProviderName:        provider.DisplayName,
				Name:                action.Name,
				Description:         action.Description,
				OperationType:       action.OperationType,
				RequiredScopes:      action.RequiredScopes,
				ProviderPermissions: action.ProviderPermissions,
				Execution:           execution,
			}
			if needle != "" && !actionMatchesQuery(summary, needle) {
				continue
			}
			matches = append(matches, summary)
		}
	}

	sort.Slice(matches, func(i, j int) bool { return matches[i].ID < matches[j].ID })
	page.Total = len(matches)
	// Check the page number before multiplying so a huge page cannot overflow
	// start/end into a negative or wrapped slice index.
	if filters.Page <= (page.Total+filters.Limit-1)/filters.Limit {
		start := (filters.Page - 1) * filters.Limit
		end := start + filters.Limit
		if end > page.Total {
			end = page.Total
		}
		page.Actions = matches[start:end]
		page.HasMore = end < page.Total
	}

	return page
}

func actionExecutionFor(provider *contract.Provider) actionExecution {
	noAuth := len(provider.AuthTypes) == 0
	if !noAuth {
		noAuth = true
		for _, auth := range provider.AuthTypes {
			if auth != models.AuthNoAuth {
				noAuth = false
				break
			}
		}
	}

	return actionExecution{LocallyExecutable: provider.Executor != nil, NoAuthRunnable: noAuth}
}

func actionMatchesQuery(action consoleActionSummary, needle string) bool {
	fields := []string{action.ID, action.Name, action.Description, action.Service, action.ProviderName}
	fields = append(fields, action.RequiredScopes...)
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}

	return false
}

func consoleActionConnections(r *web.Request, workspaceID int64) []consoleActionConnection {
	conns, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereEq("status", models.ConnectionActive).
		OrderBy("id").
		Get(r)
	out := make([]consoleActionConnection, 0, len(conns))
	if err != nil {
		return out
	}
	for _, c := range conns {
		if c.AuthType == models.AuthNoAuth {
			continue
		}
		out = append(out, consoleActionConnection{
			ID:       c.ID,
			Provider: c.Provider,
			Name:     c.Name,
			AuthType: c.AuthType,
			Status:   c.Status,
		})
	}

	return out
}

func enabledAction(r *web.Request, actionID string, workspaceID int64) (contract.ActionDefinition, *contract.Provider, bool) {
	cat := services.From(r).Catalog
	if cat == nil {
		return contract.ActionDefinition{}, nil, false
	}
	action, provider, ok := cat.Action(actionID)
	if !ok || !cat.EnabledProviders(r, workspaceID)[provider.Service] {
		return contract.ActionDefinition{}, nil, false
	}

	return action, provider, true
}

func actionNotFoundResponse() *web.Response {
	resp := web.JSON(map[string]any{"errorCode": "action_not_found", "error": "Action not found."})
	resp.Status = http.StatusNotFound

	return resp
}

type consoleActionDetail struct {
	Action        contract.ActionDefinition `json:"action"`
	ProviderName  string                    `json:"providerName"`
	Service       string                    `json:"service"`
	Execution     actionExecution           `json:"execution"`
	AgentMdURL    string                    `json:"agentMdUrl"`
	AgentMdAPIURL string                    `json:"agentMdApiUrl"`
	Connections   []consoleActionConnection `json:"connections"`
}

// ActionDetail serves GET /api/console/actions/{actionId}, including the full
// input/output schemas needed by the Console parameter list and code examples.
func ActionDetail(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionConnectionsRead, true)
	if failure != nil {
		return failure
	}
	action, provider, ok := enabledAction(r, r.PathValue("actionId"), scope.WorkspaceID())
	if !ok {
		return actionNotFoundResponse()
	}

	escapedID := url.PathEscape(action.ID)
	return web.JSON(consoleActionDetail{
		Action:        action,
		ProviderName:  provider.DisplayName,
		Service:       provider.Service,
		Execution:     actionExecutionFor(provider),
		AgentMdURL:    "/console/actions/" + escapedID + "/agent.md",
		AgentMdAPIURL: "/api/actions/" + escapedID + "/agent.md",
		Connections:   consoleActionConnectionsForService(r, scope.WorkspaceID(), provider.Service),
	})
}

// ActionAgentMarkdown serves the session-authenticated agent.md guide used by
// the Console detail link, sharing the same renderer as the runtime API.
func ActionAgentMarkdown(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionConnectionsRead, true)
	if failure != nil {
		return failure
	}
	action, provider, ok := enabledAction(r, r.PathValue("actionId"), scope.WorkspaceID())
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	resp := web.Text(catalog.RenderActionMarkdown(action, provider))
	resp.Header.Set("Content-Type", "text/markdown; charset=utf-8")

	return resp
}

func consoleActionConnectionsForService(r *web.Request, workspaceID int64, service string) []consoleActionConnection {
	all := consoleActionConnections(r, workspaceID)
	out := make([]consoleActionConnection, 0, len(all))
	for _, c := range all {
		if c.Provider == service {
			out = append(out, c)
		}
	}

	return out
}

type debugActionRequest struct {
	WorkspaceID    int64          `json:"workspaceId"`
	Input          map[string]any `json:"input"`
	ConnectionName string         `json:"connectionName"`
}

// DebugAction executes one action from the Console with the signed-in
// session's workspace boundary and runtime policy (no runtime token needed).
func DebugAction(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionConnectionsWrite, true)
	if failure != nil {
		return failure
	}
	body, err := r.JSON[debugActionRequest]()
	if err != nil {
		return consoleRuntimeError(&contract.RuntimeError{
			Code: "invalid_input", Status: http.StatusBadRequest, Message: "Invalid debug request body.",
		})
	}
	// The client-supplied ID only detects a stale tab after the session
	// workspace changed; authorization always uses the session-resolved scope.
	if body.WorkspaceID != scope.WorkspaceID() {
		return consoleRuntimeError(&contract.RuntimeError{
			Code: "workspace_mismatch", Status: http.StatusConflict,
			Message: "Workspace changed; reload the Console before running an action.",
		})
	}
	action, provider, ok := enabledAction(r, r.PathValue("actionId"), scope.WorkspaceID())
	if !ok {
		return actionNotFoundResponse()
	}
	if provider.Executor == nil {
		return consoleRuntimeError(&contract.RuntimeError{
			Code: "executor_unavailable", Status: http.StatusBadGateway,
			Message: "Action " + action.ID + " cannot be executed locally.",
		})
	}

	// Debug runs stay on local executors: SaaS/Marketplace providers have no
	// local executor, and connectionName must name an active connection in the
	// session's workspace before ExecuteAction is called.
	name := strings.TrimSpace(body.ConnectionName)
	connections := consoleActionConnectionsForService(r, scope.WorkspaceID(), provider.Service)
	if name != "" {
		found := false
		for _, c := range connections {
			if c.Name == name {
				found = true
				break
			}
		}
		if !found {
			return consoleRuntimeError(contract.Errorf(contract.ErrConnectionNotFound, "Connection %q does not exist in this workspace.", name))
		}
	}

	result, err := services.From(r).Runtime.ExecuteAction(r, &models.RuntimeToken{
		ID:          runtimesvc.ConsoleDebugTokenID,
		WorkspaceID: scope.WorkspaceID(),
	}, runtimesvc.ExecuteActionInput{
		ActionID:       action.ID,
		ConnectionName: name,
		Input:          body.Input,
		Caller:         models.CallerWeb,
	})
	if result.Body == "" {
		return consoleRuntimeError(err)
	}
	resp := web.Text(result.Body)
	resp.Status = result.Status
	resp.Header.Set("Content-Type", "application/json")
	if result.RemoteExecutionID != "" {
		resp.Header.Set("X-Owl-Remote-Execution-Id", result.RemoteExecutionID)
	}

	return resp
}

func consoleRuntimeError(err error) *web.Response {
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		body := map[string]any{"errorCode": re.Code, "error": re.Message}
		if re.Details != nil {
			body["data"] = re.Details
		}
		resp := web.JSON(body)
		resp.Status = re.Status

		return resp
	}
	if err == nil {
		err = errors.New("action execution failed")
	}
	resp := web.JSON(map[string]any{"errorCode": "internal_error", "error": err.Error()})
	resp.Status = http.StatusInternalServerError

	return resp
}
