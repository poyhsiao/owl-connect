package saasproject

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/policies"
	"app/services"
	"app/services/saas"
)

func authorize(r *web.Request) *web.Response {
	if err := auth.Authorize(r, policies.ViewDeployment()); err != nil {
		return web.Fail(err)
	}

	return nil
}

// Show handles GET /api/oauth/managed-project.
func Show(r *web.Request) *web.Response {
	if failure := authorize(r); failure != nil {
		return failure
	}
	state, err := services.From(r).Saas.State(r)
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(state)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

// Update handles PUT /api/oauth/managed-project.
func Update(r *web.Request) *web.Response {
	if failure := authorize(r); failure != nil {
		return failure
	}
	body, err := r.JSON[map[string]any]()
	if err != nil {
		return invalidInput("Provide baseUrl and projectApiKey only.")
	}
	baseURL, baseOK := body["baseUrl"].(string)
	apiKey, keyOK := body["projectApiKey"].(string)
	if len(body) != 2 || !baseOK || !keyOK {
		return invalidInput("Provide baseUrl and projectApiKey only.")
	}
	state, err := services.From(r).Saas.Configure(r, saas.ProjectConfigInput{BaseURL: baseURL, ProjectAPIKey: apiKey})
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(state)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

// Destroy handles DELETE /api/oauth/managed-project.
func Destroy(r *web.Request) *web.Response {
	if failure := authorize(r); failure != nil {
		return failure
	}
	svc := services.From(r).Saas
	if err := svc.Remove(r); err != nil {
		return fail(err)
	}
	state, err := svc.State(r)
	if err != nil {
		return fail(err)
	}

	return web.JSON(state)
}

// ProviderConfigs handles GET /api/oauth/managed-project/provider-configs.
func ProviderConfigs(r *web.Request) *web.Response {
	if failure := authorize(r); failure != nil {
		return failure
	}
	configs, err := services.From(r).Saas.ListProviderConfigs(r)
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(configs)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

// SourceShow handles GET /api/oauth/sources/{service}.
func SourceShow(r *web.Request) *web.Response {
	if failure := authorize(r); failure != nil {
		return failure
	}
	source, err := services.From(r).Saas.GetSource(r, r.PathValue("service"))
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(source)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

// SourceUpdate handles PUT /api/oauth/sources/{service}.
func SourceUpdate(r *web.Request) *web.Response {
	if failure := authorize(r); failure != nil {
		return failure
	}
	body, err := r.JSON[map[string]any]()
	if err != nil {
		return invalidInput("Use mode local, or mode saas with providerConfigId.")
	}
	mode, _ := body["mode"].(string)
	input := saas.SourceInput{Mode: mode}
	switch mode {
	case "local":
		if len(body) != 1 {
			return invalidInput("Use mode local, or mode saas with providerConfigId.")
		}
	case "saas":
		providerConfigID, ok := body["providerConfigId"].(string)
		if len(body) != 2 || !ok || providerConfigID == "" {
			return invalidInput("Use mode local, or mode saas with providerConfigId.")
		}
		input.ProviderConfigID = providerConfigID
	default:
		return invalidInput("Use mode local, or mode saas with providerConfigId.")
	}
	source, err := services.From(r).Saas.SetSource(r, r.PathValue("service"), input)
	if err != nil {
		return fail(err)
	}
	resp := web.JSON(source)
	resp.Header.Set("Cache-Control", "no-store")

	return resp
}

func invalidInput(message string) *web.Response {
	resp := web.JSON(map[string]any{"errorCode": "invalid_input", "error": message})
	resp.Status = http.StatusBadRequest

	return resp
}

func fail(err error) *web.Response {
	var saasErr *saas.Error
	if errors.As(err, &saasErr) {
		status := saasErr.StatusCode
		if status == 0 {
			status = http.StatusBadRequest
		}
		resp := web.JSON(map[string]any{"errorCode": saasErr.Code, "error": saasErr.Message})
		resp.Status = status
		if saasErr.RetryAfterHeader != "" && status == http.StatusTooManyRequests {
			resp.Header.Set("Retry-After", saasErr.RetryAfterHeader)
		}

		return resp
	}

	return web.Fail(err)
}
