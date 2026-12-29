package runtime

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	connectionsvc "app/services/connections"
	"app/services/contract"
)

// ListConnections handles GET /v1/connections.
func ListConnections(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	filter := r.URL.Query().Get("status")
	if filter != "" && filter != "active" && filter != "reauth_required" && filter != "error" && filter != "disconnected" {
		return failRuntime(&contract.RuntimeError{
			Code: "invalid_input", Status: http.StatusBadRequest,
			Message: "status must be active, reauth_required, error or disconnected.",
		})
	}

	scope, err := runtimeScope(r)
	if err != nil {
		return failRuntime(err)
	}
	rows, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(token.WorkspaceID)).
		OrderBy("id").
		Get(r)
	if err != nil {
		return failRuntime(err)
	}
	svc := services.From(r)
	apps := make([]connectedApp, 0, len(rows))
	for _, c := range rows {
		if c.AuthType != models.AuthNoAuth && scope.CheckConnection(c.Name) != nil {
			continue
		}
		if filter != "" && c.Status != models.ConnectionStatus(filter) && !(filter == "disconnected" && (c.Status == models.ConnectionDisabled || c.Status == models.ConnectionRetired)) {
			continue
		}
		p, _ := svc.Catalog.Provider(c.Provider)
		apps = append(apps, publicApp(c, p))
	}

	return web.JSON(apps)
}

// GetConnectionByID handles GET /v1/connections/by-id/{appId}.
func GetConnectionByID(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	id := r.PathValue("appId")
	q := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(token.WorkspaceID))
	var c models.Connection
	var err error
	if numeric, convErr := strconv.ParseInt(id, 10, 64); convErr == nil {
		c, err = q.WhereEq("id", numeric).First(r)
	} else {
		c, err = q.WhereEq("provider_account_id", id).First(r)
	}
	if err != nil {
		return failRuntime(contract.ErrConnectionNotFound)
	}
	if c.AuthType != models.AuthNoAuth {
		scope, err := runtimeScope(r)
		if err != nil {
			return failRuntime(err)
		}
		if err := scope.CheckConnection(c.Name); err != nil {
			return failRuntime(err)
		}
	}
	p, _ := services.From(r).Catalog.Provider(c.Provider)

	return web.JSON(publicApp(c, p))
}

// GetConnectionRequest handles GET /v1/connection-requests/{connectionRequestId}.
func GetConnectionRequest(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	handle := r.PathValue("connectionRequestId")
	q := model.Query[models.ConnectionRequest]().Scope(models.ConnectionRequestForWorkspace(token.WorkspaceID))
	var req models.ConnectionRequest
	var err error
	if numeric, convErr := strconv.ParseInt(handle, 10, 64); convErr == nil {
		req, err = q.WhereEq("id", numeric).First(r)
	} else {
		req, err = q.WhereEq("state", handle).First(r)
	}
	if err != nil {
		return failRuntime(&contract.RuntimeError{
			Code: "connection_request_not_found", Status: http.StatusNotFound,
			Message: "Connection request not found.",
		})
	}
	scope, err := runtimeScope(r)
	if err != nil {
		return failRuntime(err)
	}
	targetName, authType := req.Name, models.AuthAPIKey
	if req.ConnectionID != nil {
		if conn, lookupErr := queryConnectionByNameOrID(r, strconv.FormatInt(*req.ConnectionID, 10)); lookupErr == nil {
			targetName, authType = conn.Name, conn.AuthType
		}
	}
	if authType != models.AuthNoAuth {
		if err := scope.CheckConnection(targetName); err != nil {
			return failRuntime(err)
		}
	}
	if req.IsExpired() && req.Status == models.ConnectionRequestInitiated {
		req.Status = models.ConnectionRequestExpired
	}
	var appID *string
	if req.ConnectionID != nil {
		id := strconv.FormatInt(*req.ConnectionID, 10)
		appID = &id
	}

	return web.JSON(map[string]any{
		"connectionRequestId": req.State,
		"service":             req.Provider,
		"status":              req.Status,
		"appId":               appID,
		"errorCode":           req.ErrorCode,
		"errorMessage":        req.ErrorMessage,
		"expiresAt":           req.ExpiresAt,
		"createdAt":           req.CreatedAt,
		"updatedAt":           req.UpdatedAt,
	})
}

type apiKeyConnectInput struct {
	APIKey string         `json:"apiKey"`
	Extra  map[string]any `json:"extra"`
}

// ConnectAPIKey handles POST /v1/connections/{service}/connect/api-key.
func ConnectAPIKey(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	service := r.PathValue("service")
	svc := services.From(r)
	p, ok := svc.Catalog.Provider(service)
	if !ok || !slicesContains(p.AuthTypes, models.AuthAPIKey) {
		return failRuntime(invalidInput("Provider does not support api_key authentication."))
	}

	body, err := r.JSON[apiKeyConnectInput]()
	if err != nil {
		return failRuntime(invalidInput("Invalid JSON body."))
	}
	if strings.TrimSpace(body.APIKey) == "" {
		return failRuntime(invalidInput("apiKey is required."))
	}
	values := body.Extra
	if values == nil {
		values = map[string]any{}
	}
	values["apiKey"] = body.APIKey

	return connectWithCredential(r, token.WorkspaceID, p, models.AuthAPIKey, values, nil)
}

// ConnectAPIKeyByID handles POST /v1/connections/by-id/{appId}/connect/api-key.
func ConnectAPIKeyByID(r *web.Request) *web.Response {
	return connectByID(r, models.AuthAPIKey)
}

// ConnectCustomCredentialByID handles POST /v1/connections/by-id/{appId}/connect/custom-credential.
func ConnectCustomCredentialByID(r *web.Request) *web.Response {
	return connectByID(r, models.AuthCustomCredential)
}

func queryConnectionByNameOrID(r *web.Request, id string) (*models.Connection, error) {
	token := r.User[models.RuntimeToken]()
	q := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(token.WorkspaceID))
	if numeric, err := strconv.ParseInt(id, 10, 64); err == nil {
		c, err := q.WhereEq("id", numeric).First(r)
		return &c, err
	}
	c, err := q.WhereEq("provider_account_id", id).First(r)

	return &c, err
}

func connectByID(r *web.Request, authType models.ConnectionAuthType) *web.Response {
	token := r.User[models.RuntimeToken]()
	target, err := queryConnectionByNameOrID(r, r.PathValue("appId"))
	if err != nil {
		return failRuntime(contract.ErrConnectionNotFound)
	}
	scope, err := runtimeScope(r)
	if err != nil {
		return failRuntime(err)
	}
	if err := scope.CheckConnection(target.Name); err != nil {
		return failRuntime(err)
	}
	if target.AuthType != authType || target.Source == models.ConnectionSourceSaas || target.Status == models.ConnectionRetired {
		return failRuntime(invalidInput("Connection does not support this authentication mode."))
	}
	p, ok := services.From(r).Catalog.Provider(target.Provider)
	if !ok || !slicesContains(p.AuthTypes, authType) {
		return failRuntime(invalidInput("Provider does not support this authentication mode."))
	}
	if authType == models.AuthAPIKey {
		body, err := r.JSON[apiKeyConnectInput]()
		if err != nil || strings.TrimSpace(body.APIKey) == "" {
			return failRuntime(invalidInput("apiKey is required."))
		}
		values := body.Extra
		if values == nil {
			values = map[string]any{}
		}
		values["apiKey"] = body.APIKey
		return connectWithCredential(r, token.WorkspaceID, p, authType, values, target)
	}
	body, err := r.JSON[customCredentialConnectInput]()
	if err != nil || len(body.Values) == 0 {
		return failRuntime(invalidInput("values is required."))
	}

	return connectWithCredential(r, token.WorkspaceID, p, authType, body.Values, target)
}

type customCredentialConnectInput struct {
	Values map[string]any `json:"values"`
}

// ConnectCustomCredential handles POST /v1/connections/{service}/connect/custom-credential.
func ConnectCustomCredential(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	service := r.PathValue("service")
	svc := services.From(r)
	p, ok := svc.Catalog.Provider(service)
	if !ok || !slicesContains(p.AuthTypes, models.AuthCustomCredential) {
		return failRuntime(invalidInput("Provider does not support custom_credential authentication."))
	}

	body, err := r.JSON[customCredentialConnectInput]()
	if err != nil || len(body.Values) == 0 {
		return failRuntime(invalidInput("values is required."))
	}

	return connectWithCredential(r, token.WorkspaceID, p, models.AuthCustomCredential, body.Values, nil)
}

func connectWithCredential(r *web.Request, workspaceID int64, provider *contract.Provider, authType models.ConnectionAuthType, values map[string]any, target *models.Connection) *web.Response {
	credential, err := json.Marshal(values)
	if err != nil {
		return failRuntime(invalidInput("Invalid credential values."))
	}
	value := string(credential)
	name := "conn-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	if target != nil {
		name = target.Name
	}
	// Check the generated name as well: without it, a token with an
	// allowedConnections allowlist could create credentials for any provider.
	scope, err := runtimeScope(r)
	if err != nil {
		return failRuntime(err)
	}
	if err := scope.CheckConnection(name); err != nil {
		return failRuntime(err)
	}
	connsvc := services.From(r).Connections
	request, err := connsvc.StartRequest(r, connectionsvc.RequestInput{
		WorkspaceID: workspaceID,
		Provider:    provider.Service,
		Name:        name,
		AuthType:    authType,
		Value:       &value,
	})
	if err != nil {
		return failRuntime(err)
	}
	conn, _, err := connsvc.CompleteRequest(r, workspaceID, request.State)
	if err != nil {
		return failRuntime(err)
	}

	return web.JSON(publicApp(*conn, provider))
}

func slicesContains[T comparable](values []T, target T) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

func invalidInput(message string) *contract.RuntimeError {
	return &contract.RuntimeError{Code: "invalid_input", Status: http.StatusBadRequest, Message: message}
}
