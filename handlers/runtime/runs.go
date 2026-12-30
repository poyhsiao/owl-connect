package runtime

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/contract"
)

type runView struct {
	ID                string           `json:"id"`
	Service           string           `json:"service"`
	ActionID          string           `json:"actionId"`
	Caller            models.RunCaller `json:"caller"`
	StartedAt         time.Time        `json:"startedAt"`
	CompletedAt       *time.Time       `json:"completedAt,omitempty"`
	DurationMs        *int             `json:"durationMs,omitempty"`
	OK                bool             `json:"ok"`
	ConnectionID      *int64           `json:"connectionId,omitempty"`
	RuntimeTokenID    *int64           `json:"runtimeTokenId,omitempty"`
	Policy            json.RawMessage  `json:"policy,omitempty"`
	InputSummary      *string          `json:"inputSummary,omitempty"`
	OutputSummary     *string          `json:"outputSummary,omitempty"`
	ErrorCode         string           `json:"errorCode,omitempty"`
	ErrorMessage      *string          `json:"errorMessage,omitempty"`
	RemoteExecutionID *string          `json:"remoteExecutionId,omitempty"`
	FailureKind       *string          `json:"failureKind,omitempty"`
}

func toRunView(run models.Run) runView {
	view := runView{
		ID:                strconv.FormatInt(run.ID, 10),
		Service:           run.Service,
		ActionID:          run.Action,
		Caller:            run.Caller,
		StartedAt:         run.CreatedAt,
		DurationMs:        run.DurationMs,
		OK:                run.Status == models.RunSuccess,
		ConnectionID:      run.ConnectionID,
		RuntimeTokenID:    run.RuntimeTokenID,
		InputSummary:      run.InputSummary,
		OutputSummary:     run.OutputSummary,
		ErrorMessage:      run.ErrorMessage,
		RemoteExecutionID: run.RemoteExecutionID,
		FailureKind:       run.FailureKind,
	}
	if view.Service == "" {
		view.Service = run.Provider
	}
	if run.DurationMs != nil {
		completed := run.CreatedAt.Add(time.Duration(*run.DurationMs) * time.Millisecond)
		view.CompletedAt = &completed
	}
	if run.Policy != nil {
		view.Policy = json.RawMessage(*run.Policy)
	}
	if run.ErrorMessage != nil {
		if code, _, found := strings.Cut(*run.ErrorMessage, ": "); found {
			view.ErrorCode = code
		}
	}

	return view
}

type runsCursor struct {
	CreatedAt time.Time
	ID        int64
}

func encodeRunsCursor(c runsCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.CreatedAt.Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.ID, 10)))
}

func decodeRunsCursor(raw string) (runsCursor, bool) {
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

// ListRuns handles GET /api/runs with validation, filtering and cursor paging.
func ListRuns(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	q := r.URL.Query()
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			return failRuntime(invalidInput("limit must be an integer between 1 and 100."))
		}
		limit = parsed
	}
	var cursor *runsCursor
	if raw := q.Get("cursor"); raw != "" {
		decoded, ok := decodeRunsCursor(raw)
		if !ok {
			return failRuntime(invalidInput("Invalid cursor."))
		}
		cursor = &decoded
	}
	service := strings.TrimSpace(q.Get("service"))
	actionID := strings.TrimSpace(q.Get("actionId"))
	if len(actionID) > 256 {
		return failRuntime(invalidInput("actionId must be at most 256 characters."))
	}
	caller := strings.TrimSpace(q.Get("caller"))
	if caller != "" && caller != string(models.CallerHTTP) && caller != string(models.CallerMCP) && caller != string(models.CallerWeb) {
		return failRuntime(invalidInput("caller must be http, mcp or web."))
	}
	okFilter := strings.TrimSpace(q.Get("ok"))
	if okFilter != "" && okFilter != "true" && okFilter != "false" {
		return failRuntime(invalidInput("ok must be true or false."))
	}

	build := func() *model.Builder[models.Run] {
		b := model.Query[models.Run]().Scope(models.RunForWorkspace(token.WorkspaceID))
		if service != "" {
			b = b.WhereEq("service", service)
		}
		if actionID != "" {
			b = b.WhereEq("action", actionID)
		}
		if caller != "" {
			b = b.WhereEq("caller", caller)
		}
		if okFilter != "" {
			status := models.RunFailed
			if okFilter == "true" {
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

	rows, err := build().Limit(limit + 1).Get(r)
	if err != nil {
		return failRuntime(err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]runView, 0, len(rows))
	for _, row := range rows {
		items = append(items, toRunView(row))
	}
	response := map[string]any{"items": items}
	if hasMore {
		last := rows[len(rows)-1]
		response["nextCursor"] = encodeRunsCursor(runsCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}

	return web.JSON(response)
}

// GetRun handles GET /api/runs/{id}.
func GetRun(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return failRuntime(runNotFoundError())
	}
	row, err := model.Query[models.Run]().
		Scope(models.RunForWorkspace(token.WorkspaceID)).
		WhereEq("id", id).
		First(r)
	if err != nil {
		return failRuntime(runNotFoundError())
	}

	return web.JSON(toRunView(row))
}

func runNotFoundError() *contract.RuntimeError {
	return &contract.RuntimeError{Code: "run_not_found", Status: http.StatusNotFound, Message: "Run not found."}
}
