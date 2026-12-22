package approvals

import (
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/policies"
	"app/services/workspace"
)

type decision struct {
	Decision string `json:"decision"`
}

// Index lists pending registrations. SuperAdmin only (policy).
func Index(r *web.Request) *web.Response {
	if err := auth.Authorize(r, policies.ViewApprovals()); err != nil {
		return web.Fail(err)
	}

	pending, err := model.Query[models.User]().
		WhereEq("status", models.UserStatusPending).
		OrderBy("created_at").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("admin/Approvals", inertia.Props{"pendingUsers": pending})
}

// Decide approves (activates + provisions a personal workspace) or rejects
// (suspends) one pending account. SuperAdmin only; target must be pending.
func Decide(r *web.Request) *web.Response {
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Authorize(r, policies.ApproveUser(&target)); err != nil {
		return web.Fail(err)
	}

	decision, err := r.Validate[decision]()
	if err != nil {
		return web.Fail(err)
	}

	switch decision.Decision {
	case "approve":
		if _, err := workspace.ProvisionPersonalWorkspace(r, &target); err != nil {
			return web.Fail(err)
		}
		if err := model.Update(r, &target, db.Values{"status": models.UserStatusActive}); err != nil {
			return web.Fail(err)
		}
	case "reject":
		if err := model.Update(r, &target, db.Values{"status": models.UserStatusSuspended}); err != nil {
			return web.Fail(err)
		}
	default:
		return web.Invalid("decision", "Choose approve or reject.")
	}

	inertia.Flash(r, "status", "Decision saved.")

	return web.Back()
}
