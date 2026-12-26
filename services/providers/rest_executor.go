package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
)

// RESTRoute declares one upstream HTTP endpoint of an api_key provider.
// Path placeholders like {id} are filled from input and path-escaped.
type RESTRoute struct {
	Method      string
	Path        string
	Required    []string
	PathParams  map[string]string
	Query       []string
	Body        []string
	Headers     map[string]string
	Defaults    map[string]any
	QueryValues map[string]string
	BodyValues  map[string]any
	// NotFoundAsInvalidInput maps an upstream 404 onto invalid_input.
	NotFoundAsInvalidInput bool
	// ForwardInput sends the remaining input keys as the JSON body when Body is empty.
	ForwardInput bool
	// ForwardQuery sends all input keys as query parameters.
	ForwardQuery bool
}

// RESTSpec describes the common transport of a declarative api_key provider.
type RESTSpec struct {
	Label    string
	BaseURL  string
	Auth     APIKeyInjection
	Routes   map[string]RESTRoute
	Headers  map[string]string
	Prepare  func(action string, input map[string]any) (map[string]any, error)
	Validate func(action string, input map[string]any) error
	// Resolver overrides credential parsing when a provider needs extra fields
	// (for example a subdomain or a custom API base URL). It returns the base
	// URL, the resolved auth injection and the secret to redact.
	Resolver func(credentials string) (baseURL string, auth APIKeyAuth, secret string, err error)
	// Message extracts an error message from an upstream JSON payload.
	Message func(payload any, status int) string
	// StatusError overrides the default status-to-runtime-error mapping.
	StatusError func(status int, message string) error
	// Transform maps the upstream response into the action's output.
	Transform func(action string, payload any, headers http.Header, input map[string]any) (any, error)
	// ResolvePath, ExtraQuery and ExtraHeaders compute per-request path,
	// query and headers from the validated input.
	ResolvePath  func(action, path string, input map[string]any) (string, error)
	ExtraQuery   func(action string, input map[string]any) map[string]string
	ExtraHeaders func(action string, input map[string]any) map[string]string
	// InjectAuth adds provider-specific auth to the outgoing call when Resolver
	// is used and Auth alone is insufficient.
	InjectAuth func(call *ProviderCall, auth APIKeyAuth)
}

// ExecuteREST runs one action declared by spec against the upstream API.
func ExecuteREST(ctx context.Context, client *http.Client, spec RESTSpec, req contract.ExecuteRequest) (any, error) {
	route, ok := spec.Routes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	baseURL := spec.BaseURL
	var auth APIKeyAuth
	var secret string
	if spec.Resolver != nil {
		var err error
		baseURL, auth, secret, err = spec.Resolver(req.Credentials)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		auth, secret, err = ResolveAPIKeySecret(req.Credentials, spec.Label, spec.Auth)
		if err != nil {
			return nil, err
		}
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if spec.Validate != nil {
		if err := spec.Validate(req.ActionID, input); err != nil {
			return nil, ProviderRedactError(err, secret)
		}
	}
	if spec.Prepare != nil {
		var err error
		input, err = spec.Prepare(req.ActionID, input)
		if err != nil {
			return nil, ProviderRedactError(err, secret)
		}
	}
	for _, name := range route.Required {
		if !providerRESTPresent(input[name]) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	}

	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	path := route.Path
	for placeholder, key := range route.PathParams {
		if !strings.Contains(path, "{"+placeholder+"}") {
			continue
		}
		value, err := providerRESTPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+placeholder+"}", JSEncode(value))
	}
	if strings.Contains(path, "{") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The provider request path is incomplete.")
	}
	if spec.ResolvePath != nil {
		var err error
		path, err = spec.ResolvePath(req.ActionID, path, input)
		if err != nil {
			return nil, err
		}
	}

	query := url.Values{}
	for key, value := range route.QueryValues {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providerRESTQueryValue(value))
		}
	}
	if route.ForwardQuery {
		for key, value := range input {
			if value != nil {
				query.Set(key, providerRESTQueryValue(value))
			}
		}
	}
	if spec.ExtraQuery != nil {
		for key, value := range spec.ExtraQuery(req.ActionID, input) {
			query.Set(key, value)
		}
	}
	if auth.QueryName != "" {
		query.Set(auth.QueryName, auth.QueryValue)
	}

	headers := map[string]string{}
	for name, value := range spec.Headers {
		headers[name] = value
	}
	for name, value := range route.Headers {
		headers[name] = value
	}
	if spec.ExtraHeaders != nil {
		for name, value := range spec.ExtraHeaders(req.ActionID, input) {
			headers[name] = value
		}
	}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}

	var body any
	bodyMap := map[string]any{}
	for key, value := range route.Defaults {
		bodyMap[key] = value
	}
	for key, value := range route.BodyValues {
		bodyMap[key] = value
	}
	if auth.BodyName != "" {
		if auth.FormBody {
			query.Set(auth.BodyName, auth.BodyValue)
		} else {
			bodyMap[auth.BodyName] = auth.BodyValue
		}
	}
	usedInPathOrQuery := map[string]bool{}
	for _, key := range route.Query {
		usedInPathOrQuery[key] = true
	}
	for _, key := range route.PathParams {
		usedInPathOrQuery[key] = true
	}
	for _, key := range route.PathParams {
		query.Del(key)
		delete(bodyMap, key)
	}
	if len(route.Body) > 0 {
		for _, key := range route.Body {
			if value, ok := input[key]; ok {
				bodyMap[key] = value
			}
		}
	} else if route.ForwardInput && method != http.MethodGet && method != http.MethodDelete {
		for key, value := range input {
			if !usedInPathOrQuery[key] {
				bodyMap[key] = value
			}
		}
	}
	if len(bodyMap) > 0 {
		body = bodyMap
	}

	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	var responseHeader http.Header
	call := ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        headers,
		ResponseHeader: &responseHeader,
	}
	if spec.InjectAuth != nil {
		spec.InjectAuth(&call, auth)
	}

	raw, status, err := DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, ProviderRedactError(err, secret)
	}
	payload, parseErr := ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := ""
		if spec.Message != nil {
			message = spec.Message(payload, status)
		}
		message = ProviderRedactKey(message, secret)
		if route.NotFoundAsInvalidInput && status == http.StatusNotFound {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		if spec.StatusError != nil {
			return nil, ProviderRedactError(spec.StatusError(status, message), secret)
		}
		return nil, ProviderRedactError(ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s returned invalid JSON.", spec.Label), secret)
	}
	if spec.Transform != nil {
		out, err := spec.Transform(req.ActionID, payload, responseHeader, input)
		if err != nil {
			return nil, ProviderRedactError(err, secret)
		}
		return out, nil
	}

	return payload, nil
}

func providerRESTPresent(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case map[string]any:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	default:
		return true
	}
}

func providerRESTPathValue(input map[string]any, key string) (string, error) {
	value, ok := input[key]
	if !ok || value == nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		return typed, nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(typed), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a string or number.", key)
	}
}

func providerRESTQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if item != nil {
				parts = append(parts, providerRESTQueryValue(item))
			}
		}
		return strings.Join(parts, ",")
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

// RESTBasicAuth builds a Basic Authorization header from an apiKey and suffix.
func RESTBasicAuth(apiKey, suffix string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+suffix))
}
