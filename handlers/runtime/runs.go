package runtime

import (
	"net/http"
	"strconv"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/contract"
	runsvc "app/services/runs"
)

// ListRuns handles GET /api/runs with validation, filtering and cursor paging.
func ListRuns(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	query, err := runsvc.ParseQuery(r.URL.Query())
	if err != nil {
		return failRuntime(err)
	}
	workspace, err := runWorkspace(r, token.WorkspaceID)
	if err != nil {
		return failRuntime(err)
	}
	page, err := runsvc.List(r, workspace, query)
	if err != nil {
		return failRuntime(err)
	}
	return web.JSON(page)
}

// GetRun handles GET /api/runs/{id}.
func GetRun(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return failRuntime(runNotFoundError())
	}
	workspace, err := runWorkspace(r, token.WorkspaceID)
	if err != nil {
		return failRuntime(err)
	}
	view, err := runsvc.Find(r, workspace, id)
	if err != nil {
		return failRuntime(runNotFoundError())
	}
	return web.JSON(view)
}

func runWorkspace(r *web.Request, workspaceID int64) (*models.Workspace, error) {
	workspace, err := model.Query[models.Workspace]().WhereEq("id", workspaceID).First(r)
	if err != nil {
		return nil, err
	}
	return &workspace, nil
}

func runNotFoundError() *contract.RuntimeError {
	return &contract.RuntimeError{Code: "run_not_found", Status: http.StatusNotFound, Message: "Run not found."}
}
