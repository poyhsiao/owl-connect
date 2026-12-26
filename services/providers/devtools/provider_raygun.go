package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const raygunAPIBaseURL = "https://api.raygun.com/v3"

var raygunDeploymentFields = []string{"version", "ownerName", "emailAddress", "comment", "scmIdentifier", "scmType", "deployedAt"}

type raygunExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRaygunExecutor() *raygunExecutor {
	return &raygunExecutor{client: http.DefaultClient, baseURL: raygunAPIBaseURL}
}

type raygunRoute struct {
	method     string
	path       string
	outputKey  string
	list       bool
	delete     bool
	app        bool
	deployment bool
	errorGroup bool
	body       bool
	create     bool
	update     bool
}

var raygunRoutes = map[string]raygunRoute{
	"raygun.list_applications":     {path: "/applications", outputKey: "applications", list: true},
	"raygun.get_application":       {path: "/applications/", app: true, outputKey: "application"},
	"raygun.list_deployments":      {path: "/applications//deployments", app: true, outputKey: "deployments", list: true},
	"raygun.get_latest_deployment": {path: "/applications//deployments/latest", app: true, outputKey: "deployment"},
	"raygun.get_deployment":        {path: "/applications//deployments/", app: true, deployment: true, outputKey: "deployment"},
	"raygun.create_deployment":     {method: http.MethodPost, path: "/applications//deployments", app: true, outputKey: "deployment", body: true, create: true},
	"raygun.update_deployment":     {method: http.MethodPatch, path: "/applications//deployments/", app: true, deployment: true, outputKey: "deployment", body: true, update: true},
	"raygun.delete_deployment":     {method: http.MethodDelete, path: "/applications//deployments/", app: true, deployment: true, delete: true},
	"raygun.list_error_groups":     {path: "/applications//error-groups", app: true, outputKey: "errorGroups", list: true},
	"raygun.get_error_group":       {path: "/applications//error-groups/", app: true, errorGroup: true, outputKey: "errorGroup"},
}

func (e *raygunExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := raygunRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Raygun", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.app {
		appID, err := providers.ProviderInputString(input, "applicationIdentifier")
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "/applications/", "/applications/"+providers.JSEncode(appID), 1)
	}
	if route.deployment {
		id, err := providers.ProviderInputString(input, "deploymentIdentifier")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	if route.errorGroup {
		id, err := providers.ProviderInputString(input, "errorGroupIdentifier")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}

	query := url.Values{}
	if route.list {
		if value, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
			return nil, err
		} else if ok {
			query.Set("count", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(value))
		}
		if items, ok, err := providers.ProviderStringList(input, "orderBy"); err != nil {
			return nil, err
		} else if ok {
			query.Set("orderBy", strings.Join(items, ","))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	call := providers.ProviderCall{
		Method:         route.method,
		URL:            target,
		Headers:        map[string]string{"Authorization": auth.HeaderValue},
		ResponseHeader: &http.Header{},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body {
		body := map[string]any{}
		for _, key := range raygunDeploymentFields {
			if value, ok := input[key]; ok {
				body[key] = value
			}
		}
		if route.create {
			if _, ok := body["version"]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "version is required.")
			}
		}
		if route.update && len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one deployment field is required.")
		}
		call.Body = body
		call.Headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(raygunStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if route.delete {
		return map[string]any{
			"applicationIdentifier": input["applicationIdentifier"],
			"deploymentIdentifier":  input["deploymentIdentifier"],
			"deleted":               true,
		}, nil
	}
	if route.list {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Raygun %s response must be an array.", route.outputKey)
		}
		pagination := map[string]any{"count": len(items)}
		if value, err := strconv.Atoi(strings.TrimSpace(call.ResponseHeader.Get("x-raygun-total-count"))); err == nil {
			pagination["totalCount"] = value
		}
		if links := raygunParseLinks(call.ResponseHeader.Get("link")); len(links) > 0 {
			pagination["links"] = links
		}
		return map[string]any{route.outputKey: items, "pagination": pagination}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Raygun %s response must be an object.", route.outputKey)
	}

	return map[string]any{route.outputKey: object}, nil
}

func raygunStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "title", "message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
	}
	if message == "" {
		message = "Raygun request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}

func raygunParseLinks(value string) map[string]string {
	links := map[string]string{}
	for _, part := range strings.Split(value, ",") {
		trimmed := strings.TrimSpace(part)
		urlEnd := strings.Index(trimmed, ">")
		relIndex := strings.Index(trimmed, `rel="`)
		if !strings.HasPrefix(trimmed, "<") || urlEnd <= 1 || relIndex == -1 {
			continue
		}
		relStart := relIndex + len(`rel="`)
		relEnd := strings.Index(trimmed[relStart:], `"`)
		if relEnd == -1 {
			continue
		}
		links[trimmed[relStart:relStart+relEnd]] = trimmed[1:urlEnd]
	}

	return links
}
