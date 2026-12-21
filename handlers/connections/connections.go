package connections

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"app/models"
	"app/policies"
	"app/services"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type requestForm struct {
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	Value     string `json:"value"`
	ReturnURI string `json:"return_uri"`
}

func (f *requestForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Provider, rule.Required, rule.Max(100)),
		rule.Field(&f.Name, rule.Max(100)),
		rule.Field(&f.ReturnURI, rule.Max(2048)),
	)
}

type requestCompleteForm struct {
	State string `json:"state"`
}

func (f *requestCompleteForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.State, rule.Required, rule.Max(64)))
}

// Index lists the Connections, Connection Requests and Retirements of the
// current Workspace. Requires connections.read.
func Index(r *web.Request) *web.Response {
	workspace, err := workspaceFrom(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionConnectionsRead)); err != nil {
		return web.Fail(err)
	}

	connections, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspace.ID)).
		OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	requests, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspace.ID)).
		OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	retirements, err := services.NewConnectionService().ListRetirements(r, workspace.ID)
	if err != nil {
		return web.Fail(err)
	}

	requestState, _ := r.Session().Value[string]("request_state")

	return inertia.Render("connections/Connections", inertia.Props{
		"workspace":    workspace,
		"connections":  connections,
		"requests":     requests,
		"retirements":  retirements,
		"requestState": requestState,
	})
}

// StoreRequest starts a Connection Request for the Workspace. When the
// deployment has a managed project and a hosted OAuth source for the provider,
// the request is hosted and the browser is sent to the authorization URL;
// otherwise it is a local request carrying the credential. Requires
// connections.write.
func StoreRequest(r *web.Request) *web.Response {
	workspace, err := workspaceFrom(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionConnectionsWrite)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[requestForm]()
	if err != nil {
		return web.Fail(err)
	}
	if form.ReturnURI != "" {
		if _, ok := localReturnPath(form.ReturnURI); !ok {
			return web.Invalid("return_uri", "The return URI must be a path on this site.")
		}
	}

	input := services.SaasRequestInput{WorkspaceID: workspace.ID, Provider: form.Provider, Name: form.Name}
	if form.ReturnURI != "" {
		input.ReturnURI = &form.ReturnURI
	}
	hosted, err := services.NewSaasService().StartRequest(r, input)
	if err != nil {
		return web.Fail(err)
	}
	if hosted != nil {
		return web.Redirect(hosted.AuthorizationURL)
	}

	if form.Value == "" {
		return web.Invalid("value", "The value field is required.")
	}
	request, err := services.NewConnectionService().StartRequest(r, services.RequestInput{
		WorkspaceID: workspace.ID,
		Provider:    form.Provider,
		Name:        form.Name,
		Kind:        models.ConnectionRequestLocal,
		Value:       &form.Value,
	})
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Put("request_state", request.State)

	return web.Back()
}

// SaasComplete is the public completion callback the hosted OAuth returnUri
// points at. The state is the only handle the browser carries back: it polls
// the request under a lease and then redirects to the stored return URI, which
// must be a local path.
func SaasComplete(r *web.Request) *web.Response {
	state := r.URL.Query().Get("request")
	if state == "" || len(state) > 64 {
		return web.Abort(http.StatusBadRequest)
	}
	request, err := services.NewSaasService().CompleteByState(r, state)
	if err != nil {
		if errors.Is(err, services.ErrConnectionRecordNotFound) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	target := "/"
	if request.ReturnURI != nil {
		if path, ok := localReturnPath(*request.ReturnURI); ok {
			target = path
		}
	}

	return web.Redirect(target)
}

// localReturnPath accepts only a path on this site, never another origin or a
// scheme-relative URL, so a stored return URI cannot be used as an open
// redirect.
func localReturnPath(raw string) (string, bool) {
	if raw == "" || strings.Contains(raw, "\\") || strings.HasPrefix(raw, "//") {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/") {
		return "", false
	}

	return parsed.RequestURI(), true
}

// Update completes a pending local Connection Request, creating or rotating
// the Connection. Requires connections.write.
func Update(r *web.Request) *web.Response {
	workspace, err := workspaceFrom(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionConnectionsWrite)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[requestCompleteForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, _, err := services.NewConnectionService().CompleteRequest(r, workspace.ID, form.State); err != nil {
		return web.Fail(connectionError(err))
	}
	r.Session().Forget("request_state")

	return web.Back()
}

type credentialForm struct {
	Revision    int64  `json:"revision"`
	Credentials string `json:"credentials"`
}

func (f *credentialForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Revision, rule.Required),
		rule.Field(&f.Credentials, rule.Required),
	)
}

// UpdateCredential rotates one Connection credential. The submitted
// revision must still be current, so a stale form cannot overwrite a newer
// credential. Requires connections.write.
func UpdateCredential(r *web.Request) *web.Response {
	workspace, err := workspaceFrom(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionConnectionsWrite)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[credentialForm]()
	if err != nil {
		return web.Fail(err)
	}
	connectionID, err := r.PathInt("connection")
	if err != nil {
		return web.Fail(err)
	}
	if _, err := services.NewConnectionService().UpdateConnection(r, workspace.ID, connectionID, form.Revision, form.Credentials); err != nil {
		return web.Fail(connectionError(err))
	}

	return web.Back()
}

// Destroy retires one Connection and keeps its audit record. Requires
// connections.delete.
func Destroy(r *web.Request) *web.Response {
	workspace, err := workspaceFrom(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionConnectionsDelete)); err != nil {
		return web.Fail(err)
	}
	connectionID, err := r.PathInt("connection")
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r.Context())
	if _, err := services.NewConnectionService().RetireConnection(r, workspace.ID, connectionID, user.ID, "retired from console"); err != nil {
		return web.Fail(connectionError(err))
	}

	return web.Back()
}

func connectionError(err error) error {
	var runtimeError *services.RuntimeError
	if errors.As(err, &runtimeError) && runtimeError.Code == services.ErrCredentialInvalid.Code {
		var invalid validation.Errors
		invalid.Add("credentials", runtimeError.Error())

		return &web.InputError{Fields: invalid}
	}
	switch {
	case errors.Is(err, services.ErrConnectionRecordNotFound):
		return &db.NotFoundError{Table: "connections"}
	case errors.Is(err, services.ErrConnectionRequestExpired),
		errors.Is(err, services.ErrConnectionRequestSettled),
		errors.Is(err, services.ErrConnectionStaleRevision),
		errors.Is(err, services.ErrConnectionRetired):
		var invalid validation.Errors
		invalid.Add("connection", err.Error())

		return &web.InputError{Fields: invalid}
	}

	return err
}

func workspaceFrom(r *web.Request) (*models.Workspace, error) {
	user := models.CurrentUser(r.Context())
	sessionWorkspaceID, _ := r.Session().Value[int64](models.CurrentWorkspaceSessionKey)
	workspaceID, err := services.CurrentWorkspaceID(r, sessionWorkspaceID, user)
	if err != nil {
		return nil, err
	}
	workspace, err := model.Query[models.Workspace]().WhereEq("id", workspaceID).First(r)
	if err != nil {
		return nil, err
	}

	return &workspace, nil
}
