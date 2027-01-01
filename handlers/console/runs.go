package console

import (
	"errors"

	"go.laravel.com/web"

	"app/models"
	"app/services/contract"
	runsvc "app/services/runs"
)

// RunsIndex serves GET /api/console/runs for the signed-in Console session.
// It shares filtering, keyset paging and audit views with GET /api/runs, but
// resolves the Workspace from the session and enforces runs.read.
func RunsIndex(r *web.Request) *web.Response {
	scope, failure := guard(r, models.PermissionRunsRead, true)
	if failure != nil {
		return failure
	}
	query, err := runsvc.ParseQuery(r.URL.Query())
	if err != nil {
		var re *contract.RuntimeError
		if errors.As(err, &re) {
			resp := web.JSON(map[string]any{"errorCode": re.Code, "error": re.Message})
			resp.Status = re.Status
			return resp
		}
		return web.Fail(err)
	}
	page, err := runsvc.ListForConsole(r, scope.Access.Workspace, query)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(page)
}
