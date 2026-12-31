package connections

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"app/middleware"
	"app/models"
	"app/services"
	connectionsvc "app/services/connections"
	"app/services/contract"
	runtimesvc "app/services/runtime"
	"app/services/saas"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type requestForm struct {
	Provider             string `json:"provider"`
	Name                 string `json:"name"`
	Value                string `json:"value"`
	ReturnURI            string `json:"return_uri"`
	AuthorizationOptions string `json:"authorization_options"`
}

func (f *requestForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Provider, rule.Required, rule.Max(100)),
		rule.Field(&f.Name, rule.Max(100)),
		rule.Field(&f.ReturnURI, rule.Max(2048)),
		rule.Field(&f.AuthorizationOptions, rule.Max(50*500)),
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
	scope, failure := middleware.GuardCurrent(r, models.PermissionConnectionsRead, true)
	if failure != nil {
		return failure
	}
	workspaceID := scope.WorkspaceID()

	connections, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	requests, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspaceID)).
		OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	retirements, err := services.From(r).Connections.ListRetirements(r, workspaceID)
	if err != nil {
		return web.Fail(err)
	}

	requestState, _ := r.Session().Value[string]("request_state")

	return inertia.Render("connections/Connections", inertia.Props{
		"workspace":    scope.Access.Workspace,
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
	scope, failure := middleware.GuardCurrent(r, models.PermissionConnectionsWrite, true)
	if failure != nil {
		return failure
	}
	workspaceID := scope.WorkspaceID()
	form, err := r.Validate[requestForm]()
	if err != nil {
		return web.Fail(err)
	}
	if form.ReturnURI != "" {
		if _, ok := localReturnPath(form.ReturnURI); !ok {
			return web.Invalid("return_uri", "The return URI must be a path on this site.")
		}
	}

	input := saas.RequestInput{WorkspaceID: workspaceID, Provider: form.Provider, Name: form.Name}
	if form.ReturnURI != "" {
		input.ReturnURI = &form.ReturnURI
	}
	hosted, err := services.From(r).Saas.StartRequest(r, input)
	if err != nil {
		return web.Fail(err)
	}
	if hosted != nil {
		return web.Redirect(hosted.AuthorizationURL)
	}

	if provider, ok := services.From(r).Catalog.Provider(form.Provider); ok && provider.OAuth2 != nil && form.Value == "" {
		input := connectionsvc.StartOAuthInput{
			WorkspaceID: workspaceID,
			Provider:    form.Provider,
			Name:        form.Name,
		}
		if form.ReturnURI != "" {
			input.ReturnURI = &form.ReturnURI
		}
		options := []string{}
		for _, part := range strings.Split(form.AuthorizationOptions, ",") {
			if option := strings.TrimSpace(part); option != "" {
				options = append(options, option)
			}
		}
		if len(options) > 0 {
			input.AuthorizationOptions = options
		}
		start, err := services.From(r).Connections.StartOAuthAuthorization(r, input)
		if err != nil {
			return web.Fail(connectionFlowError(err))
		}
		rememberOAuthFlowSecret(r, start.State, start.FlowSecret)
		return web.Redirect(start.AuthorizationURL)
	}

	// A no_auth provider needs no credential: the connection is virtual and
	// has no stored row (reference connection-service.ts connectWithoutAuth).
	if provider, ok := services.From(r).Catalog.Provider(form.Provider); ok && runtimesvc.ProviderSupportsNoAuth(provider) && form.Value == "" {
		name := form.Name
		if name == "" {
			name = "default"
		}
		inertia.Flash(r, "status", "Connected "+provider.Service+" ("+name+").")
		return web.Back()
	}

	if form.Value == "" {
		return web.Invalid("value", "The value field is required.")
	}
	request, err := services.From(r).Connections.StartRequest(r, connectionsvc.RequestInput{
		WorkspaceID: workspaceID,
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
	request, err := services.From(r).Saas.CompleteByState(r, state)
	if err != nil {
		if errors.Is(err, connectionsvc.ErrConnectionRecordNotFound) {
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

// OAuthCallback is the public local OAuth2 completion endpoint. The state is
// the only handle the browser carries back; it is single-use and carries the
// Workspace. Failures after a state is consumed redirect to the Console with a
// readable message.
func OAuthCallback(r *web.Request) *web.Response {
	query := r.URL.Query()
	state := query.Get("state")
	flowSecret := ""
	if state != "" && len(state) <= 64 {
		flowSecret = takeOAuthFlowSecret(r, state)
	}
	result, err := services.From(r).Connections.CompleteOAuthCallback(r, state, flowSecret, query)
	target := "/console/connections"
	if result != nil && result.ReturnURI != "" {
		if path, ok := localReturnPath(result.ReturnURI); ok {
			target = path
		}
	}
	if err != nil {
		var runtimeError *contract.RuntimeError
		if result == nil || !errors.As(err, &runtimeError) || runtimeError.Code == contract.ErrInvalidOAuthState.Code {
			return web.Fail(connectionFlowError(err))
		}
		inertia.Flash(r, "error", runtimeError.Message)
		return web.Redirect(target)
	}

	message := "Connected " + result.Connection.Provider + " (" + result.Connection.Name + ")."
	inertia.Flash(r, "status", message)

	return web.Redirect(target)
}

const oauthFlowSecretsSessionKey = "oauth_flow_secrets"

func rememberOAuthFlowSecret(r *web.Request, state, secret string) {
	secrets, _ := r.Session().Value[map[string]string](oauthFlowSecretsSessionKey)
	if secrets == nil {
		secrets = map[string]string{}
	}
	secrets[state] = secret
	r.Session().Put(oauthFlowSecretsSessionKey, secrets)
}

func takeOAuthFlowSecret(r *web.Request, state string) string {
	secrets, _ := r.Session().Value[map[string]string](oauthFlowSecretsSessionKey)
	if len(secrets) == 0 {
		return ""
	}
	secret := secrets[state]
	delete(secrets, state)
	if len(secrets) == 0 {
		r.Session().Forget(oauthFlowSecretsSessionKey)
	} else {
		r.Session().Put(oauthFlowSecretsSessionKey, secrets)
	}

	return secret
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
	scope, failure := middleware.GuardCurrent(r, models.PermissionConnectionsWrite, true)
	if failure != nil {
		return failure
	}
	form, err := r.Validate[requestCompleteForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, _, err := services.From(r).Connections.CompleteRequest(r, scope.WorkspaceID(), form.State); err != nil {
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
	scope, failure := middleware.GuardCurrent(r, models.PermissionConnectionsWrite, true)
	if failure != nil {
		return failure
	}
	form, err := r.Validate[credentialForm]()
	if err != nil {
		return web.Fail(err)
	}
	connectionID, err := r.PathInt("connection")
	if err != nil {
		return web.Fail(err)
	}
	if _, err := services.From(r).Connections.UpdateConnection(r, scope.WorkspaceID(), connectionID, form.Revision, form.Credentials); err != nil {
		return web.Fail(connectionError(err))
	}

	return web.Back()
}

// Destroy retires one Connection and keeps its audit record. Requires
// connections.delete.
func Destroy(r *web.Request) *web.Response {
	scope, failure := middleware.GuardCurrent(r, models.PermissionConnectionsDelete, true)
	if failure != nil {
		return failure
	}
	connectionID, err := r.PathInt("connection")
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r.Context())
	if _, err := services.From(r).Connections.RetireConnection(r, scope.WorkspaceID(), connectionID, user.ID, "retired from console"); err != nil {
		return web.Fail(connectionError(err))
	}

	return web.Back()
}

func connectionFlowError(err error) error {
	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) {
		return &web.Error{
			Status:  runtimeError.Status,
			Message: runtimeError.Message,
			Header:  http.Header{"X-Error-Code": {runtimeError.Code}},
			Err:     runtimeError,
		}
	}

	return err
}

func connectionError(err error) error {
	var runtimeError *contract.RuntimeError
	if errors.As(err, &runtimeError) && runtimeError.Code == contract.ErrCredentialInvalid.Code {
		var invalid validation.Errors
		invalid.Add("credentials", runtimeError.Error())

		return &web.InputError{Fields: invalid}
	}
	switch {
	case errors.Is(err, connectionsvc.ErrConnectionRecordNotFound):
		return &db.NotFoundError{Table: "connections"}
	case errors.Is(err, connectionsvc.ErrConnectionRequestExpired),
		errors.Is(err, connectionsvc.ErrConnectionRequestSettled),
		errors.Is(err, connectionsvc.ErrConnectionStaleRevision),
		errors.Is(err, connectionsvc.ErrConnectionRetired):
		var invalid validation.Errors
		invalid.Add("connection", err.Error())

		return &web.InputError{Fields: invalid}
	}

	return err
}
