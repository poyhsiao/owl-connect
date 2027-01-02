package connections

import (
	"encoding/json"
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

const maxCredentialBytes = 50 * 1024

type requestForm struct {
	Provider             string            `json:"provider"`
	Name                 string            `json:"name"`
	AuthType             string            `json:"auth_type"`
	Value                string            `json:"value"`
	Values               map[string]string `json:"values"`
	ReturnURI            string            `json:"return_uri"`
	AuthorizationOptions string            `json:"authorization_options"`
}

func (f *requestForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Provider, rule.Required, rule.Max(100)),
		rule.Field(&f.Name, rule.Max(100)),
		rule.Field(&f.AuthType, rule.Max(40)),
		rule.Field(&f.Value, rule.Max(maxCredentialBytes)),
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

	provider, providerKnown := services.From(r).Catalog.Provider(form.Provider)
	authType := models.ConnectionAuthType(form.AuthType)
	if authType == "" {
		authType = models.AuthAPIKey
	}
	// An explicit credential or local auth method stays on the local path even
	// when the deployment has a hosted OAuth source for this provider.
	localOAuth := (form.AuthType == "" || authType == models.AuthOAuth2) && form.Value == "" && len(form.Values) == 0
	if localOAuth {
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
	}

	if providerKnown && provider.OAuth2 != nil && localOAuth {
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
	if providerKnown && runtimesvc.ProviderSupportsNoAuth(provider) &&
		(authType == models.AuthAPIKey || authType == models.AuthNoAuth) && form.Value == "" && len(form.Values) == 0 {
		name := form.Name
		if name == "" {
			name = "default"
		}
		inertia.Flash(r, "status", "Connected "+provider.Service+" ("+name+").")
		return web.Back()
	}

	if authType != models.AuthAPIKey && authType != models.AuthCustomCredential {
		return web.Invalid("auth_type", "Choose a supported authentication method.")
	}
	if providerKnown {
		if _, supported := credentialFields(provider, authType); !supported {
			return web.Invalid("auth_type", "Provider does not support this authentication method.")
		}
	}
	value := form.Value
	if len(form.Values) > 0 {
		encoded, invalid := credentialValuesJSON(provider, authType, form.Values)
		if invalid != nil {
			return invalid
		}
		value = encoded
	}
	if value == "" {
		return web.Invalid("value", "The value field is required.")
	}
	requestInput := connectionsvc.RequestInput{
		WorkspaceID: workspaceID,
		Provider:    form.Provider,
		Name:        form.Name,
		AuthType:    authType,
		Kind:        models.ConnectionRequestLocal,
		Value:       &value,
	}
	if form.ReturnURI != "" {
		requestInput.ReturnURI = &form.ReturnURI
	}
	request, err := services.From(r).Connections.StartRequest(r, requestInput)
	if err != nil {
		return web.Fail(connectionFlowError(err))
	}
	if len(form.Values) > 0 {
		// The typed credential form submits a complete credential set, so it
		// settles the local request immediately instead of requiring a second
		// completion step on the connections page.
		if _, _, err := services.From(r).Connections.CompleteRequest(r, workspaceID, request.State); err != nil {
			return web.Fail(connectionError(err))
		}
		inertia.Flash(r, "status", "Connected "+form.Provider+" ("+request.Name+").")
		return web.Back()
	}
	r.Session().Put("request_state", request.State)

	return web.Back()
}

// credentialFields returns the credential fields accepted for a provider's
// auth method. Catalog metadata omits the implicit apiKey field for api_key
// setups, so it is added here to match apiKeyCredentialFields in the reference
// runtime.
func credentialFields(provider *contract.Provider, authType models.ConnectionAuthType) ([]contract.AuthField, bool) {
	if provider == nil {
		return nil, false
	}
	supported := false
	for _, candidate := range provider.AuthTypes {
		if candidate == authType {
			supported = true
			break
		}
	}
	if !supported {
		return nil, false
	}
	var fields []contract.AuthField
	for _, setup := range provider.Auth {
		if setup.Type == authType {
			fields = append(fields, setup.Fields...)
			break
		}
	}
	if authType == models.AuthAPIKey {
		fields = append([]contract.AuthField{{
			Key:       "apiKey",
			Label:     "API key",
			InputType: "password",
			Required:  true,
			Secret:    true,
		}}, fields...)
	}

	return fields, true
}

// credentialValuesJSON turns typed credential form fields into the credential
// payload stored and validated by the connection service. Only declared fields
// are accepted and required fields must be present before any Connection
// Request is created.
func credentialValuesJSON(provider *contract.Provider, authType models.ConnectionAuthType, values map[string]string) (string, *web.Response) {
	fields, supported := credentialFields(provider, authType)
	if !supported {
		return "", web.Invalid("auth_type", "Provider does not support this authentication method.")
	}
	allowed := make(map[string]contract.AuthField, len(fields))
	total := 0
	for _, field := range fields {
		allowed[field.Key] = field
		total += len(field.Key)
	}
	if len(allowed) == 0 {
		return "", web.Invalid("values", "Credential fields are not declared for this provider.")
	}
	payload := map[string]string{}
	for _, field := range fields {
		v := values[field.Key]
		trimmed := strings.TrimSpace(v)
		if field.Required && trimmed == "" {
			return "", web.Invalid("values["+field.Key+"]", field.Label+" is required.")
		}
		if trimmed != "" {
			total += len(field.Key) + len(v)
			payload[field.Key] = v
		}
	}
	for key := range values {
		if _, ok := allowed[key]; !ok {
			return "", web.Invalid("values["+key+"]", "Unexpected credential field: "+key+".")
		}
	}
	if total > maxCredentialBytes {
		return "", web.Invalid("values", "Credential values are too large.")
	}
	// payload is map[string]string, so marshaling cannot fail.
	encoded, _ := json.Marshal(payload)

	return string(encoded), nil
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
	inertia.Flash(r, "oauth_completed_service", result.Connection.Provider)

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
	Revision    int64                     `json:"revision"`
	Credentials string                    `json:"credentials"`
	AuthType    models.ConnectionAuthType `json:"auth_type"`
	Values      map[string]string         `json:"values"`
}

func (f *credentialForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Revision, rule.Required),
		rule.Field(&f.Credentials, rule.Max(maxCredentialBytes)),
		rule.Field(&f.AuthType, rule.Max(40)),
	)
}

// UpdateCredential rotates one Connection credential and, when submitted,
// persists the selected auth type with it. The submitted revision must still
// be current, so a stale form cannot overwrite a newer credential. Requires
// connections.write.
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
	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(scope.WorkspaceID())).
		WhereEq("id", connectionID).
		First(r)
	if err != nil {
		if db.IsNotFound(err) {
			return web.Fail(&db.NotFoundError{Table: "connections"})
		}
		return web.Fail(err)
	}
	provider, providerKnown := services.From(r).Catalog.Provider(connection.Provider)
	authType := models.ConnectionAuthType(form.AuthType)
	if authType != "" && authType != models.AuthAPIKey && authType != models.AuthCustomCredential {
		return web.Invalid("auth_type", "Choose a supported authentication method.")
	}
	if !providerKnown && len(form.Values) > 0 {
		return web.Invalid("values", "Credential fields are not declared for this provider.")
	}
	if providerKnown {
		requested := authType
		if requested == "" {
			requested = connection.AuthType
		}
		if _, supported := credentialFields(provider, requested); !supported {
			return web.Invalid("auth_type", "Provider does not support this authentication method.")
		}
		if len(form.Values) > 0 {
			encoded, invalid := credentialValuesJSON(provider, requested, form.Values)
			if invalid != nil {
				return invalid
			}
			form.Credentials = encoded
		}
	}
	if len(form.Values) == 0 && form.Credentials == "" {
		return web.Invalid("credentials", "The credentials field is required.")
	}
	if _, err := services.From(r).Connections.UpdateConnection(r, scope.WorkspaceID(), connectionID, form.Revision, form.Credentials, authType); err != nil {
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
