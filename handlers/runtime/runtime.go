package runtime

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/contract"
	runtimesvc "app/services/runtime"
	"app/services/saas"
)

// Guard authenticates /v1 callers by Bearer runtime token. The token's
// workspace is the isolation boundary (ADR-0006); a missing, revoked, or
// expired token is rejected before any handler runs.
func Guard() web.Middleware {
	verifier, err := runtimesvc.RuntimeJWTVerifier()
	if err != nil {
		slog.Error("runtime JWT verifier configuration is invalid", "error", err)
	}

	return auth.Via(func(r *web.Request) (*models.RuntimeToken, error) {
		return runtimesvc.AuthenticateBearer(r, r.BearerToken(), verifier)
	})
}

// connectionRef carries the connection identity fields accepted by action and
// proxy requests.
type connectionRef struct {
	Connection     string `json:"connection"`
	ConnectionName string `json:"connectionName"`
	Alias          string `json:"alias"`
	ConnectionID   string `json:"connectionId"`
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// resolve follows the reference precedence: body name or alias, then
// connector-alias header, then query name or alias; connection id comes from
// x-oo-connector-app-id or body.connectionId.
func (c connectionRef) resolve(r *web.Request) (name, id string) {
	return firstNonEmpty(c.Connection, c.ConnectionName, c.Alias,
			r.Header.Get("x-oo-connector-alias"), r.URL.Query().Get("connectionName"), r.URL.Query().Get("alias")),
		firstNonEmpty(r.Header.Get("x-oo-connector-app-id"), c.ConnectionID)
}

type executeRequest struct {
	connectionRef
	Input map[string]any `json:"input"`
}

// ExecuteAction handles POST /v1/actions/{actionId}.
func ExecuteAction(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()

	body, err := r.JSON[executeRequest]()
	if err != nil && r.ContentLength > 0 {
		return web.Fail(err)
	}
	name, id := body.connectionRef.resolve(r)

	result, err := services.From(r).Runtime.ExecuteAction(r, token, runtimesvc.ExecuteActionInput{
		ActionID:       r.PathValue("actionId"),
		ConnectionName: name,
		ConnectionID:   id,
		Input:          body.Input,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return failRuntime(err)
	}

	resp := web.Text(result.Body)
	resp.Status = result.Status
	resp.Header.Set("Content-Type", "application/json")
	if result.RemoteExecutionID != "" {
		resp.Header.Set("X-Owl-Remote-Execution-Id", result.RemoteExecutionID)
	}
	if result.Status >= http.StatusBadRequest {
		var re *contract.RuntimeError
		if errors.As(runtimesvc.ReplayedRuntimeError(result.Status, result.Body), &re) {
			if re.RemoteExecutionID != "" && result.RemoteExecutionID == "" {
				resp.Header.Set("X-Owl-Remote-Execution-Id", re.RemoteExecutionID)
			}
			if re.RetryAfter != "" && (re.Status == http.StatusTooManyRequests || re.Status == http.StatusServiceUnavailable || re.Status == http.StatusBadGateway) {
				resp.Header.Set("Retry-After", re.RetryAfter)
			}
		}
	}

	return resp
}

// ListProviders handles GET /v1/providers. Only migrated providers appear.
func ListProviders(r *web.Request) *web.Response {
	_ = r.User[models.RuntimeToken]()

	servicesFilter := r.URL.Query()["service"]
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	all := services.From(r).Catalog.Providers()
	if len(servicesFilter) == 0 && query == "" {
		return web.JSON(all)
	}

	allowed := make(map[string]bool, len(servicesFilter))
	for _, service := range servicesFilter {
		allowed[service] = true
	}
	matches := make([]*contract.Provider, 0)
	for _, p := range all {
		if len(allowed) > 0 && !allowed[p.Service] {
			continue
		}
		if query != "" {
			authTypes := make([]string, 0, len(p.AuthTypes))
			for _, authType := range p.AuthTypes {
				authTypes = append(authTypes, string(authType))
			}
			fields := []string{p.Service, p.DisplayName, strings.Join(p.Categories, " "), strings.Join(authTypes, " ")}
			if !strings.Contains(strings.ToLower(strings.Join(fields, " ")), query) {
				continue
			}
		}
		matches = append(matches, p)
	}

	return web.JSON(matches)
}

// GetProvider handles GET /v1/providers/{service}.
func GetProvider(r *web.Request) *web.Response {
	_ = r.User[models.RuntimeToken]()

	p, ok := services.From(r).Catalog.Provider(r.PathValue("service"))
	if !ok {
		return failRuntime(contract.ErrServiceNotFound)
	}

	return web.JSON(p)
}

// GetProviderSetup handles GET /v1/providers/{service}/setup. It returns form
// metadata and OAuth client configuration status, never credentials.
func GetProviderSetup(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	service := r.PathValue("service")
	svc := services.From(r)
	p, ok := svc.Catalog.Provider(service)
	if !ok {
		return failRuntime(contract.ErrServiceNotFound)
	}

	payload := map[string]any{"service": service, "auth": p.Auth}
	if p.OAuth2 != nil {
		saasSource := false
		if _, err := svc.Saas.Project(r); err == nil {
			source, err := svc.Saas.GetSource(r, service)
			if err != nil {
				return failRuntime(saas.RuntimeError(err))
			}
			if source.Mode == "saas" {
				_, config, err := svc.Saas.ResolveConfig(r, service, source.ProviderConfigID, source.ManagedProjectID)
				if err != nil {
					return failRuntime(saas.RuntimeError(err))
				}
				payload["oauthClient"] = map[string]any{
					"configured":            true,
					"customClientAvailable": false,
					"expectedRedirectUri":   config.CallbackURL,
					"missingFields":         []string{},
					"secretConfigured":      true,
					"requestedScopes":       config.EffectiveScopes,
				}
				saasSource = true
			}
		} else if !errors.Is(err, saas.ErrSaasNotConfigured) {
			return failRuntime(saas.RuntimeError(err))
		}
		if !saasSource {
			summary, err := svc.Connections.OAuthProviderSummaryFor(r, token.WorkspaceID, service)
			if err != nil {
				return failRuntime(err)
			}
			if summary != nil {
				payload["oauthClient"] = map[string]any{
					"configured":          summary.Configured,
					"expectedRedirectUri": summary.ExpectedRedirectURI,
					"missingFields":       summary.MissingFields,
					"secretConfigured":    summary.SecretConfigured,
					"requestedScopes":     summary.RequestedScopes,
				}
			}
		}
	}

	return web.JSON(payload)
}

// ListActions handles GET /v1/actions.
func ListActions(r *web.Request) *web.Response {
	_ = r.User[models.RuntimeToken]()

	return web.JSON(services.From(r).Catalog.Actions())
}

// GetAction handles GET /v1/actions/{actionId}.
func GetAction(r *web.Request) *web.Response {
	_ = r.User[models.RuntimeToken]()

	a, _, ok := services.From(r).Catalog.Action(r.PathValue("actionId"))
	if !ok {
		return failRuntime(contract.ErrActionNotFound)
	}

	return web.JSON(a)
}

type searchResult struct {
	catalog.ActionSearchResult
	Authenticated bool `json:"authenticated"`
}

// SearchActions handles GET /v1/actions/search and /api/actions/search.
func SearchActions(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	if q == "" {
		q = strings.TrimSpace(query.Get("query"))
	}
	if q == "" || len(q) > 256 {
		return failRuntime(invalidInput("q must be a non-empty string of at most 256 characters."))
	}
	limit := 10
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 50 {
			return failRuntime(invalidInput("limit must be an integer between 1 and 50."))
		}
		limit = parsed
	}

	found := services.From(r).Catalog.SearchActions(catalog.ActionSearchOptions{
		Query:   q,
		Service: strings.TrimSpace(query.Get("service")),
		Limit:   limit,
	})
	conns, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(token.WorkspaceID)).
		Get(r)
	if err != nil {
		return failRuntime(err)
	}
	authenticated := make(map[string]bool, len(conns))
	for _, c := range conns {
		if c.Status == models.ConnectionActive && c.AuthType != models.AuthNoAuth {
			authenticated[c.Provider] = true
		}
	}

	items := make([]searchResult, 0, len(found))
	for _, item := range found {
		isAuthenticated := authenticated[item.Service]
		if !isAuthenticated && services.From(r).Marketplace != nil {
			if available, err := services.From(r).Marketplace.ProviderAvailable(r, token.WorkspaceID, item.Service); err == nil && available {
				isAuthenticated = true
			}
		}
		items = append(items, searchResult{
			ActionSearchResult: item,
			Authenticated:      isAuthenticated,
		})
	}

	return web.JSON(items)
}

func failRuntime(err error) *web.Response {
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		body := map[string]any{
			"errorCode": re.Code,
			"error":     re.Message,
		}
		if re.RemoteExecutionID != "" {
			body["remoteExecutionId"] = re.RemoteExecutionID
		}
		if re.FailureKind != "" {
			body["failureKind"] = re.FailureKind
		}
		if re.RetryAfter != "" {
			body["retryAfter"] = re.RetryAfter
		}
		if re.Details != nil {
			body["data"] = re.Details
		}
		resp := web.JSON(body)
		resp.Status = re.Status
		if re.RemoteExecutionID != "" {
			resp.Header.Set("X-Owl-Remote-Execution-Id", re.RemoteExecutionID)
		}
		if re.RetryAfter != "" && (re.Status == http.StatusTooManyRequests || re.Status == http.StatusServiceUnavailable || re.Status == http.StatusBadGateway) {
			resp.Header.Set("Retry-After", re.RetryAfter)
		}

		return resp
	}
	var ve *runtimesvc.EventVerificationError
	if errors.As(err, &ve) {
		resp := web.JSON(map[string]any{
			"errorCode": ve.Code,
			"error":     ve.Message,
		})
		resp.Status = ve.Status

		return resp
	}

	resp := web.JSON(map[string]any{
		"errorCode": "internal_error",
		"error":     err.Error(),
	})
	resp.Status = http.StatusInternalServerError

	return resp
}
