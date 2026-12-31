package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"app/models"
	"app/services/catalog"
	"app/services/contract"
	"app/services/runs"
)

// SaaSExecutor is the consumer-defined boundary to managed SaaS execution.
// saas.Service satisfies it; runtime never imports the saas package.
type SaaSExecutor interface {
	ExecuteAction(ctx context.Context, connection *models.Connection, actionID string, input map[string]any) (any, string, error)
	ExecuteProxy(ctx context.Context, connection *models.Connection, service, endpoint, method string, query map[string]string, headers map[string]string, body []byte, contentType string) (contract.RemoteProxyResult, error)
}

type targetKind int

const (
	targetLocal targetKind = iota
	targetSaas
	targetMarketplace
)

type executionTarget struct {
	kind           targetKind
	connection     *models.Connection
	marketplaceKey string
	// virtual marks a synthesized no_auth connection: it has no connections
	// row, so it must not be written as a Run's connection reference.
	virtual bool
}

// auditConnection returns the Connection a Run may reference. Virtual
// no_auth connections do not exist in the connections table.
func (t *executionTarget) auditConnection() *models.Connection {
	if t.virtual {
		return nil
	}
	return t.connection
}

func (rt *Runtime) resolveTarget(ctx context.Context, token *models.RuntimeToken, scope *Scope, service, name, connectionID string) (*executionTarget, error) {
	if rt.Marketplace != nil {
		if err := rt.Marketplace.Load(ctx); err != nil {
			return nil, err
		}
	}
	if rt.Marketplace != nil && connectionID != "" && rt.Marketplace.AcceptsConnectionID(connectionID, service) {
		if alias, ok := rt.Marketplace.ConnectionAlias(); ok && name != "" && name != alias {
			return nil, &contract.RuntimeError{
				Code: "invalid_input", Status: http.StatusBadRequest,
				Message: "Connection alias and connection id identify different connections.",
			}
		}
		return rt.marketplaceTarget(ctx, token, scope, service)
	}
	if rt.Marketplace != nil && connectionID == "" {
		if alias, ok := rt.Marketplace.ConnectionAlias(); ok && name == alias {
			return rt.marketplaceTarget(ctx, token, scope, service)
		}
	}
	connection, err := resolveConnection(ctx, token, scope, service, name, connectionID)
	if err == nil {
		if connection.Source == models.ConnectionSourceSaas {
			return &executionTarget{kind: targetSaas, connection: connection}, nil
		}
		return &executionTarget{kind: targetLocal, connection: connection}, nil
	}
	// No stored connection: a provider that supports no_auth answers with a
	// virtual connection (reference connection-service.ts:274-300). An
	// explicit unknown connection id never falls back.
	if connectionID == "" && isConnectionNotFound(err) {
		if target, ok := rt.noAuthTarget(token, service, name); ok {
			return target, nil
		}
	}
	var runtimeErr *contract.RuntimeError
	if connectionID == "" && (name == "" || name == "default") && rt.Marketplace != nil &&
		errors.As(err, &runtimeErr) && runtimeErr.Code == contract.ErrConnectionNotFound.Code {
		target, marketplaceErr := rt.marketplaceTarget(ctx, token, scope, service)
		if marketplaceErr == nil {
			return target, nil
		}
		var policyErr *contract.RuntimeError
		if !isConnectionNotFound(marketplaceErr) &&
			!(errors.As(marketplaceErr, &policyErr) && policyErr.Code == contract.ErrPolicyDenied.Code) {
			return nil, marketplaceErr
		}
	}
	return nil, err
}

func (rt *Runtime) marketplaceTarget(ctx context.Context, token *models.RuntimeToken, scope *Scope, service string) (*executionTarget, error) {
	if rt.Marketplace == nil {
		return nil, contract.Errorf(contract.ErrConnectionNotFound, "Connection %q does not exist.", "default")
	}
	alias, ok := rt.Marketplace.ConnectionAlias()
	if !ok {
		return nil, contract.Errorf(contract.ErrConnectionNotFound, "Connection %q does not exist.", "default")
	}
	available, err := rt.Marketplace.ProviderAvailable(ctx, token.WorkspaceID, service)
	if err != nil {
		return nil, err
	}
	if !available {
		return nil, contract.Errorf(contract.ErrConnectionNotFound, "Connection %q for provider %s does not exist.", alias, service)
	}
	// The virtual Marketplace alias is subject to the same connection policy
	// as stored connections; a token allowlist rule may grant the alias or *.
	if decision := scope.DecideConnection(alias); !decision.Allowed {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "%s", decision.Message)
	}

	return &executionTarget{kind: targetMarketplace, marketplaceKey: alias}, nil
}

// noAuthTarget synthesizes the virtual no_auth connection for a provider that
// accepts no credential. It is not subject to connection grants: reference
// mcp.ts:475 and connection-service.ts:269-293 allow no_auth connections
// without a connection allowlist rule.
func (rt *Runtime) noAuthTarget(token *models.RuntimeToken, service, name string) (*executionTarget, bool) {
	provider, ok := rt.Catalog.Provider(service)
	if !ok || !ProviderSupportsNoAuth(provider) {
		return nil, false
	}
	if name == "" {
		name = "default"
	}

	return &executionTarget{
		kind: targetLocal,
		connection: &models.Connection{
			WorkspaceID: token.WorkspaceID,
			Provider:    service,
			Name:        name,
			AuthType:    models.AuthNoAuth,
			Status:      models.ConnectionActive,
		},
		virtual: true,
	}, true
}

// ProviderSupportsNoAuth reports whether the provider declares no_auth as one
// of its accepted auth types.
func ProviderSupportsNoAuth(provider *contract.Provider) bool {
	for _, authType := range provider.AuthTypes {
		if authType == models.AuthNoAuth {
			return true
		}
	}
	return false
}

func isConnectionNotFound(err error) bool {
	var runtimeErr *contract.RuntimeError
	return errors.As(err, &runtimeErr) && runtimeErr.Code == contract.ErrConnectionNotFound.Code
}

func marketplaceRuntimeError(err error) error {
	var marketplaceErr *catalog.MarketplaceError
	if !errors.As(err, &marketplaceErr) {
		return err
	}
	status := marketplaceErr.Status
	if status == 0 {
		status = http.StatusBadRequest
	}
	code := marketplaceErr.Code
	if code == "" {
		code = "marketplace_unavailable"
	}
	kind := "invalid_input"
	switch status {
	case http.StatusUnauthorized:
		kind = "unauthorized"
	case http.StatusPaymentRequired:
		kind = "payment_required"
	case http.StatusForbidden:
		kind = "forbidden"
	case http.StatusNotFound:
		kind = "not_found"
	case http.StatusConflict:
		kind = "conflict"
	case http.StatusRequestEntityTooLarge:
		kind = "too_large"
	case http.StatusTooManyRequests:
		kind = "rate_limited"
	case http.StatusInternalServerError:
		kind = "internal"
	case http.StatusNotImplemented:
		kind = "unsupported"
	case http.StatusBadGateway:
		kind = "upstream"
	case http.StatusServiceUnavailable:
		kind = "unavailable"
	case http.StatusGatewayTimeout:
		kind = "timeout"
	}

	return &contract.RuntimeError{
		Code:        code,
		Status:      status,
		Message:     marketplaceErr.Message,
		FailureKind: kind,
		RetryAfter:  marketplaceErr.RetryAfter,
		Details:     safeMarketplaceDetails(marketplaceErr.Details),
	}
}

// safeMarketplaceDetails forwards only the bounded retry hint from an
// upstream failure; arbitrary Marketplace error data is never exposed to /v1
// callers or stored in idempotency records.
func safeMarketplaceDetails(details any) any {
	values, ok := details.(map[string]any)
	if !ok {
		return nil
	}
	retryAfter, ok := values["retryAfterSeconds"]
	if !ok {
		return nil
	}
	switch retryAfter.(type) {
	case json.Number, float64:
		return map[string]any{"retryAfterSeconds": retryAfter}
	default:
		return nil
	}
}

func applyErrorMetadata(outcome *runs.Outcome, err error) {
	if err == nil {
		return
	}
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) {
		return
	}
	if runtimeErr.RemoteExecutionID != "" {
		outcome.RemoteExecutionID = runtimeErr.RemoteExecutionID
	}
	if runtimeErr.FailureKind != "" {
		outcome.FailureKind = runtimeErr.FailureKind
	}
}
