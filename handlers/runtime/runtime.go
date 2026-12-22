package runtime

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/contract"
	runtimesvc "app/services/runtime"
)

// Guard authenticates /v1 callers by Bearer runtime token. The token's
// workspace is the isolation boundary (ADR-0006); a missing, revoked, or
// expired token is rejected before any handler runs.
func Guard() web.Middleware {
	return auth.Via(func(r *web.Request) (*models.RuntimeToken, error) {
		return runtimesvc.AuthenticateRuntimeToken(r, r.BearerToken())
	})
}

type executeRequest struct {
	Connection string         `json:"connection"`
	Input      map[string]any `json:"input"`
}

// ExecuteAction handles POST /v1/actions/{actionId}.
func ExecuteAction(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()

	body, err := r.JSON[executeRequest]()
	if err != nil && r.ContentLength > 0 {
		return web.Fail(err)
	}

	result, err := services.From(r).Runtime.ExecuteAction(r, token, runtimesvc.ExecuteActionInput{
		ActionID:       r.PathValue("actionId"),
		ConnectionName: body.Connection,
		Input:          body.Input,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return failRuntime(err)
	}

	resp := web.Text(result.Body)
	resp.Status = result.Status
	resp.Header.Set("Content-Type", "application/json")

	return resp
}

// ListProviders handles GET /v1/providers. Only migrated providers appear.
func ListProviders(r *web.Request) *web.Response {
	_ = r.User[models.RuntimeToken]()

	return web.JSON(catalog.DefaultCatalog().Providers())
}

// GetProvider handles GET /v1/providers/{service}.
func GetProvider(r *web.Request) *web.Response {
	_ = r.User[models.RuntimeToken]()

	p, ok := catalog.DefaultCatalog().Provider(r.PathValue("service"))
	if !ok {
		return failRuntime(contract.ErrServiceNotFound)
	}

	return web.JSON(p)
}

// ListActions handles GET /v1/actions.
func ListActions(r *web.Request) *web.Response {
	_ = r.User[models.RuntimeToken]()

	return web.JSON(catalog.DefaultCatalog().Actions())
}

func failRuntime(err error) *web.Response {
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		resp := web.JSON(map[string]any{
			"errorCode": re.Code,
			"error":     re.Message,
		})
		resp.Status = re.Status

		return resp
	}

	resp := web.JSON(map[string]any{
		"errorCode": "internal_error",
		"error":     err.Error(),
	})
	resp.Status = http.StatusInternalServerError

	return resp
}
