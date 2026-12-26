package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const g2BaseURL = "https://data.g2.com"

type g2QueryParam struct {
	name     string
	encoding string
}

type g2BodySpec struct {
	contentType  string
	mode         string
	resourceType string
	resourceID   string
	fields       map[string]string
}

type g2EndpointSpec struct {
	path          string
	method        string
	pathParams    map[string]string
	query         map[string]g2QueryParam
	body          *g2BodySpec
	emptyResponse bool
}

type g2Executor struct {
	client  *http.Client
	baseURL string
}

func NewG2Executor() *g2Executor {
	return &g2Executor{client: http.DefaultClient, baseURL: g2BaseURL}
}

func (e *g2Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "G2", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	secret := auth.HeaderValue
	action := strings.TrimPrefix(req.ActionID, "g2.")
	spec, ok := g2Endpoints[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by g2.", req.ActionID)
	}
	for inputKey := range spec.pathParams {
		if _, err := providers.ProviderInputString(req.Input, inputKey); err != nil {
			return nil, err
		}
	}
	path := spec.path
	for inputKey, placeholder := range spec.pathParams {
		value, _ := providers.ProviderInputString(req.Input, inputKey)
		path = strings.ReplaceAll(path, "{"+placeholder+"}", providers.JSEncode(value))
	}
	query := url.Values{}
	for inputKey, parameter := range spec.query {
		value, exists := req.Input[inputKey]
		if !exists || value == nil {
			continue
		}
		switch parameter.encoding {
		case "deepObject":
			filters, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object of dimension filters.", inputKey)
			}
			for field, filter := range filters {
				query.Set(parameter.name+"["+field+"]", providers.ProviderStringValue(filter))
			}
		case "repeat":
			if items, ok := value.([]any); ok {
				for _, item := range items {
					query.Add(parameter.name, providers.ProviderStringValue(item))
				}
			} else {
				query.Add(parameter.name, providers.ProviderStringValue(value))
			}
		case "comma":
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(parameter.name, strings.Join(parts, ","))
			} else {
				query.Set(parameter.name, providers.ProviderStringValue(value))
			}
		default:
			query.Set(parameter.name, providers.ProviderStringValue(value))
		}
	}
	method := spec.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/vnd.api+json", "authorization": secret}
	var body any
	if spec.body != nil {
		headers["content-type"] = spec.body.contentType
		body = g2BuildBody(spec.body, req.Input)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path + "?" + query.Encode(), Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), strings.TrimPrefix(secret, "Bearer "))
	}
	if status == http.StatusNoContent {
		return map[string]any{"success": true}, nil
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, strings.TrimPrefix(secret, "Bearer "))
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "G2 response must be a JSON object")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(g2Error(status, object), strings.TrimPrefix(secret, "Bearer "))
	}
	if spec.emptyResponse {
		return object, nil
	}
	links, _ := object["links"].(map[string]any)
	out := make(map[string]any, len(object)+2)
	for key, value := range object {
		out[key] = value
	}
	out["nextCursor"] = g2Cursor(links["next"], "page[after]")
	out["previousCursor"] = g2Cursor(links["prev"], "page[before]")
	return out, nil
}

func g2BuildBody(spec *g2BodySpec, input map[string]any) any {
	values := map[string]any{}
	for inputKey, name := range spec.fields {
		if value, exists := input[inputKey]; exists && value != nil {
			values[name] = value
		}
	}
	switch spec.mode {
	case "attributes":
		data := map[string]any{"type": spec.resourceType}
		if spec.resourceID != "" {
			data["id"] = input[spec.resourceID]
		}
		data["attributes"] = values
		return map[string]any{"data": data}
	case "resource":
		return map[string]any{"data": map[string]any{"type": spec.resourceType, "id": values["id"]}}
	case "resources":
		ids, _ := values["id"].([]any)
		data := make([]any, 0, len(ids))
		for _, id := range ids {
			data = append(data, map[string]any{"type": spec.resourceType, "id": id})
		}
		return map[string]any{"data": data}
	default:
		return values
	}
}

func g2Cursor(value any, parameter string) any {
	href, _ := value.(string)
	if href == "" {
		if object, ok := value.(map[string]any); ok {
			href, _ = object["href"].(string)
		}
	}
	if href == "" {
		return nil
	}
	parsed, err := url.Parse(href)
	if err != nil {
		return nil
	}
	cursor := parsed.Query().Get(parameter)
	if cursor == "" {
		return nil
	}
	return cursor
}

func g2Error(status int, payload map[string]any) error {
	errors, _ := payload["errors"].([]any)
	details := make([]string, 0, len(errors)*3)
	for _, item := range errors {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"title", "detail", "code"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				details = append(details, strings.TrimSpace(text))
			}
		}
	}
	message := "G2 request failed (" + strconv.Itoa(status) + ")"
	if len(details) > 0 {
		message += ": " + strings.Join(details, "; ")
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
