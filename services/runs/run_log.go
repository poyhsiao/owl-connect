package runs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

// View is the audit-facing representation of one Run, shared by the Runtime
// token API and the Console session API.
type View struct {
	ID                string           `json:"id"`
	Service           string           `json:"service"`
	ActionID          string           `json:"actionId"`
	Caller            models.RunCaller `json:"caller"`
	StartedAt         time.Time        `json:"startedAt"`
	CompletedAt       *time.Time       `json:"completedAt,omitempty"`
	CreatedAtLabel    string           `json:"createdAtLabel,omitempty"`
	DurationMs        *int             `json:"durationMs,omitempty"`
	OK                bool             `json:"ok"`
	ConnectionID      *int64           `json:"connectionId,omitempty"`
	ConnectionName    *string          `json:"connectionName,omitempty"`
	RuntimeTokenID    *int64           `json:"runtimeTokenId,omitempty"`
	Policy            json.RawMessage  `json:"policy,omitempty"`
	InputSummary      *string          `json:"inputSummary,omitempty"`
	OutputSummary     *string          `json:"outputSummary,omitempty"`
	ErrorCode         string           `json:"errorCode,omitempty"`
	ErrorMessage      *string          `json:"errorMessage,omitempty"`
	RemoteExecutionID *string          `json:"remoteExecutionId,omitempty"`
	FailureKind       *string          `json:"failureKind,omitempty"`
}

type Page struct {
	Items      []View `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}

type ServiceOption struct {
	Service string `json:"service"`
	Count   int    `json:"count"`
}

type runsCursor struct {
	CreatedAt time.Time
	ID        int64
}

func encodeCursor(c runsCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.CreatedAt.Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.ID, 10)))
}

func decodeCursor(raw string) (runsCursor, bool) {
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return runsCursor{}, false
	}
	parts := strings.Split(string(data), "|")
	if len(parts) != 2 {
		return runsCursor{}, false
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	id, idErr := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || idErr != nil || id <= 0 {
		return runsCursor{}, false
	}

	return runsCursor{CreatedAt: ts, ID: id}, true
}

// Query holds the validated filter and keyset paging inputs.
type Query struct {
	Limit    int
	Cursor   *runsCursor
	Service  string
	ActionID string
	Caller   models.RunCaller
	OK       *bool
}

func invalidQuery(message string) error {
	return &contract.RuntimeError{Code: "invalid_input", Status: http.StatusBadRequest, Message: message}
}

// ParseQuery validates run listing query parameters.
func ParseQuery(values url.Values) (Query, error) {
	q := ParseFilters(values)
	if raw := values.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			return q, invalidQuery("limit must be an integer between 1 and 100.")
		}
		q.Limit = parsed
	}
	if raw := values.Get("cursor"); raw != "" {
		decoded, ok := decodeCursor(raw)
		if !ok {
			return q, invalidQuery("Invalid cursor.")
		}
		q.Cursor = &decoded
	}
	if len(values.Get("actionId")) > 256 {
		return q, invalidQuery("actionId must be at most 256 characters.")
	}
	if raw := strings.TrimSpace(values.Get("caller")); raw != "" &&
		raw != string(models.CallerHTTP) && raw != string(models.CallerMCP) && raw != string(models.CallerWeb) {
		return q, invalidQuery("caller must be http, mcp or web.")
	}
	if raw := strings.TrimSpace(values.Get("ok")); raw != "" && raw != "true" && raw != "false" {
		return q, invalidQuery("ok must be true or false.")
	}
	return q, nil
}

// ParseFilters normalizes individual filter parameters, dropping only invalid
// fields. It backs the Console page's URL state so one bad parameter does not
// erase the remaining filters.
func ParseFilters(values url.Values) Query {
	q := Query{Limit: 50}
	q.Service = strings.TrimSpace(values.Get("service"))
	q.ActionID = strings.TrimSpace(values.Get("actionId"))
	if len(q.ActionID) > 256 {
		q.ActionID = ""
	}
	switch strings.TrimSpace(values.Get("caller")) {
	case string(models.CallerHTTP):
		q.Caller = models.CallerHTTP
	case string(models.CallerMCP):
		q.Caller = models.CallerMCP
	case string(models.CallerWeb):
		q.Caller = models.CallerWeb
	}
	switch strings.TrimSpace(values.Get("ok")) {
	case "true":
		ok := true
		q.OK = &ok
	case "false":
		ok := false
		q.OK = &ok
	}
	return q
}

// Filters returns the normalized filter values for URL state.
func (q Query) Filters() map[string]string {
	filters := map[string]string{
		"service":  q.Service,
		"actionId": q.ActionID,
		"caller":   string(q.Caller),
		"ok":       "",
	}
	if q.OK != nil {
		filters["ok"] = strconv.FormatBool(*q.OK)
	}
	return filters
}

func formatTime(value time.Time, timezone string) string {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return value.In(time.UTC).Format("2006-01-02 15:04 MST")
	}
	return value.In(location).Format("2006-01-02 15:04 MST")
}

func toView(row models.Run, timezone string, connectionNames map[int64]string) View {
	view := View{
		ID:                strconv.FormatInt(row.ID, 10),
		Service:           row.Service,
		ActionID:          row.Action,
		Caller:            row.Caller,
		StartedAt:         row.CreatedAt,
		DurationMs:        row.DurationMs,
		OK:                row.Status == models.RunSuccess,
		ConnectionID:      row.ConnectionID,
		RuntimeTokenID:    row.RuntimeTokenID,
		InputSummary:      row.InputSummary,
		OutputSummary:     row.OutputSummary,
		ErrorMessage:      row.ErrorMessage,
		RemoteExecutionID: row.RemoteExecutionID,
		FailureKind:       row.FailureKind,
	}
	if view.Service == "" {
		view.Service = row.Provider
	}
	if row.DurationMs != nil {
		completed := row.CreatedAt.Add(time.Duration(*row.DurationMs) * time.Millisecond)
		view.CompletedAt = &completed
	}
	if row.Policy != nil {
		view.Policy = json.RawMessage(*row.Policy)
	}
	if row.ErrorMessage != nil {
		if code, _, found := strings.Cut(*row.ErrorMessage, ": "); found {
			view.ErrorCode = code
		}
	}
	if row.ConnectionID != nil {
		if name, ok := connectionNames[*row.ConnectionID]; ok {
			view.ConnectionName = &name
		}
	}

	return view
}

func buildQuery(workspaceID int64, q Query, cursor *runsCursor) *model.Builder[models.Run] {
	b := model.Query[models.Run]().Scope(models.RunForWorkspace(workspaceID))
	if q.Service != "" {
		b = b.WhereRaw("coalesce(nullif(service, ''), provider) = ?", q.Service)
	}
	if q.ActionID != "" {
		b = b.WhereEq("action", q.ActionID)
	}
	if q.Caller != "" {
		b = b.WhereEq("caller", q.Caller)
	}
	if q.OK != nil {
		status := models.RunFailed
		if *q.OK {
			status = models.RunSuccess
		}
		b = b.WhereEq("status", status)
	}
	if cursor != nil {
		b = b.WhereGroup(func(g *model.Builder[models.Run]) *model.Builder[models.Run] {
			return g.WhereLt("created_at", cursor.CreatedAt).
				OrWhereGroup(func(same *model.Builder[models.Run]) *model.Builder[models.Run] {
					return same.WhereEq("created_at", cursor.CreatedAt).WhereLt("id", cursor.ID)
				})
		})
	}
	return b.OrderByDesc("created_at").OrderByDesc("id")
}

// List returns one filtered, keyset-paged page of runs scoped to a Workspace.
func List(ctx context.Context, workspace *models.Workspace, q Query) (Page, error) {
	return list(ctx, workspace, q, false)
}

// ListForConsole enriches a page with the Workspace timezone label and
// connection display names for Console row rendering.
func ListForConsole(ctx context.Context, workspace *models.Workspace, q Query) (Page, error) {
	return list(ctx, workspace, q, true)
}

func list(ctx context.Context, workspace *models.Workspace, q Query, console bool) (Page, error) {
	rows, err := buildQuery(workspace.ID, q, q.Cursor).Limit(q.Limit + 1).Get(ctx)
	if err != nil {
		return Page{}, err
	}
	hasMore := len(rows) > q.Limit
	if hasMore {
		rows = rows[:q.Limit]
	}

	names := make(map[int64]string)
	if console {
		names, err = connectionNamesFor(ctx, workspace.ID, rows)
		if err != nil {
			return Page{}, err
		}
	}

	page := Page{Items: make([]View, 0, len(rows))}
	for _, row := range rows {
		view := toView(row, workspace.Timezone, names)
		if console {
			view.CreatedAtLabel = formatTime(row.CreatedAt, workspace.Timezone)
		}
		page.Items = append(page.Items, view)
	}
	if hasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(runsCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}

	return page, nil
}

// Find returns the full audit view of one run inside a Workspace.
func Find(ctx context.Context, workspace *models.Workspace, id int64) (View, error) {
	row, err := model.Query[models.Run]().
		Scope(models.RunForWorkspace(workspace.ID)).
		WhereEq("id", id).
		First(ctx)
	if err != nil {
		return View{}, err
	}
	return toView(row, workspace.Timezone, nil), nil
}

// ServiceOptions counts a Workspace's runs by displayed service for Console
// filter menus. The aggregation runs in the database so page loads never
// materialize retained run payloads; legacy rows with an empty service fall
// back to provider, matching toView and buildQuery.
func ServiceOptions(ctx context.Context, workspaceID int64) ([]ServiceOption, error) {
	type row struct {
		Service string `db:"service"`
		Count   int    `db:"count"`
	}
	rows, err := db.From(ctx).Select[row](ctx, `
		select coalesce(nullif(service, ''), provider) as service, count(*) as count
		from runs
		where workspace_id = ?
		group by coalesce(nullif(service, ''), provider)
		order by count desc, service asc`, workspaceID)
	if err != nil {
		return nil, err
	}
	options := make([]ServiceOption, 0, len(rows))
	for _, item := range rows {
		options = append(options, ServiceOption{Service: item.Service, Count: item.Count})
	}
	return options, nil
}

func connectionNamesFor(ctx context.Context, workspaceID int64, rows []models.Run) (map[int64]string, error) {
	seen := make(map[int64]bool)
	ids := make([]int64, 0)
	for _, row := range rows {
		if row.ConnectionID != nil && !seen[*row.ConnectionID] {
			seen[*row.ConnectionID] = true
			ids = append(ids, *row.ConnectionID)
		}
	}
	names := make(map[int64]string)
	if len(ids) == 0 {
		return names, nil
	}
	connections, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereIn("id", ids).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, conn := range connections {
		names[conn.ID] = conn.Name
	}
	return names, nil
}
