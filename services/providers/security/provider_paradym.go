package security

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const paradymAPIBaseURL = "https://api.paradym.id"

type paradymExecutor struct {
	client  *http.Client
	baseURL string
}

func NewParadymExecutor() *paradymExecutor {
	return &paradymExecutor{client: http.DefaultClient, baseURL: paradymAPIBaseURL}
}

type paradymRoute struct {
	method   string
	path     string
	suffix   string
	pathKey  string
	query    []string
	bodyKeys []string
	required []string
	result   string
}

var paradymRoutes = map[string]paradymRoute{
	"paradym.list_projects": {
		path: "/v1/projects", result: "projects",
	},
	"paradym.create_openid4vc_credential_offer": {
		method: http.MethodPost, path: "/v1/projects/", suffix: "/openid4vc/issuance/offer", pathKey: "projectId",
		bodyKeys: []string{"credentials"}, required: []string{"projectId"}, result: "offer",
	},
	"paradym.get_openid4vc_issuance_session": {
		path: "/v1/projects/", suffix: "/openid4vc/issuance", pathKey: "projectId",
		required: []string{"projectId", "openId4VcIssuanceId"}, result: "issuance",
	},
	"paradym.list_openid4vc_issuance_sessions": {
		path: "/v1/projects/", suffix: "/openid4vc/issuance", pathKey: "projectId",
		query:    []string{"sort", "filter[id]", "page[size]", "page[after]", "page[before]", "filter[status]"},
		required: []string{"projectId"}, result: "issuances",
	},
	"paradym.create_openid4vc_verification_request": {
		method: http.MethodPost, path: "/v1/projects/", suffix: "/openid4vc/verification/request", pathKey: "projectId",
		bodyKeys: []string{"presentationTemplateId", "requireResponseEncryption"},
		required: []string{"projectId", "presentationTemplateId"}, result: "verification",
	},
	"paradym.get_openid4vc_verification_session": {
		path: "/v1/projects/", suffix: "/openid4vc/verification", pathKey: "projectId",
		required: []string{"projectId", "openId4VcVerificationId"}, result: "verification",
	},
	"paradym.list_openid4vc_verification_sessions": {
		path: "/v1/projects/", suffix: "/openid4vc/verification", pathKey: "projectId",
		query:    []string{"sort", "filter[id]", "page[size]", "page[after]", "page[before]", "filter[status]", "filter[presentationTemplateId]"},
		required: []string{"projectId"}, result: "verifications",
	},
	"paradym.list_sd_jwt_vc_credential_templates": {
		path: "/v1/projects/", suffix: "/templates/credentials/sd-jwt-vc", pathKey: "projectId",
		query: paradymTemplateQuery(), required: []string{"projectId"}, result: "templates",
	},
	"paradym.list_mdoc_credential_templates": {
		path: "/v1/projects/", suffix: "/templates/credentials/mdoc", pathKey: "projectId",
		query: paradymTemplateQuery(), required: []string{"projectId"}, result: "templates",
	},
	"paradym.list_presentation_templates": {
		path: "/v1/projects/", suffix: "/templates/presentations", pathKey: "projectId",
		query:    []string{"sort", "filter[id]", "page[size]", "page[after]", "page[before]", "search[name]"},
		required: []string{"projectId"}, result: "templates",
	},
	"paradym.list_issued_credentials": {
		path: "/v1/projects/", suffix: "/issuance", pathKey: "projectId",
		query: []string{"sort", "filter[id]", "page[size]", "page[after]", "page[before]", "filter[status]",
			"filter[format]", "filter[credentialTemplateId]", "filter[exchange]"},
		required: []string{"projectId"}, result: "credentials",
	},
}

var paradymQueryKeys = map[string]string{
	"sort": "sort", "filterId": "filter[id]", "pageSize": "page[size]",
	"pageAfter": "page[after]", "pageBefore": "page[before]",
	"filterStatus": "filter[status]", "filterFormat": "filter[format]",
	"filterCredentialTemplateId": "filter[credentialTemplateId]", "filterExchange": "filter[exchange]",
	"filterPresentationTemplateId": "filter[presentationTemplateId]", "filterType": "filter[type]",
	"searchName": "search[name]", "filterArchived": "filter[archived]", "filterRevocable": "filter[revocable]",
}

func paradymTemplateQuery() []string {
	return []string{"sort", "filter[id]", "page[size]", "page[after]", "page[before]",
		"filter[type]", "search[name]", "filter[archived]", "filter[revocable]"}
}

func (e *paradymExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := paradymRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Paradym", providers.APIKeyHeader("X-Access-Token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	path += route.suffix
	switch req.ActionID {
	case "paradym.get_openid4vc_issuance_session":
		path += "/" + providers.JSEncode(providers.ProviderOptionalString(input, "openId4VcIssuanceId"))
	case "paradym.get_openid4vc_verification_session":
		path += "/" + providers.JSEncode(providers.ProviderOptionalString(input, "openId4VcVerificationId"))
	}
	query := url.Values{}
	for inputKey, queryKey := range paradymQueryKeys {
		if !paradymContains(route.query, queryKey) {
			continue
		}
		if value, present := input[inputKey]; present && value != nil {
			query.Set(queryKey, providers.ProviderStringValue(value))
		}
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json", "content-type": "application/json"}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	var body any
	if len(route.bodyKeys) > 0 {
		payload := map[string]any{}
		for _, key := range route.bodyKeys {
			if value, present := input[key]; present && value != nil {
				payload[key] = value
			}
		}
		body = payload
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(paradymStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paradym returned an invalid JSON payload."), secret)
	}
	if data, ok := record["data"].(map[string]any); ok {
		record = data
	}
	if req.ActionID == "paradym.list_projects" {
		projects, _ := record["projects"].([]any)
		if projects == nil {
			if data, ok := record["data"].([]any); ok {
				projects = data
			}
		}
		if projects == nil {
			projects = []any{}
		}
		return map[string]any{"projects": projects, "raw": record}, nil
	}
	out := map[string]any{"raw": record}
	if route.result != "" {
		value, ok := record[route.result].([]any)
		if !ok {
			if data, ok := record["data"].([]any); ok {
				value = data
			}
		}
		if ok {
			out[route.result] = value
			if meta, ok := record["meta"].(map[string]any); ok {
				out["pagination"] = meta
			}
			return out, nil
		}
		object, ok := record[route.result].(map[string]any)
		if !ok {
			object = record
		}
		out[route.result] = object
	}

	return out, nil
}

func paradymContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}

	return false
}

func paradymStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
