package productivity

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bloomerangBaseURL = "https://api.bloomerang.co/v2"

// bloomerangExecutor implements Bloomerang's constituent read actions.
type bloomerangExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBloomerangExecutor() *bloomerangExecutor {
	return &bloomerangExecutor{client: http.DefaultClient, baseURL: bloomerangBaseURL}
}

func (e *bloomerangExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bloomerang", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bloomerang.list_constituents":
		query := url.Values{}
		for _, name := range []string{"skip", "take", "customFieldId"} {
			if err := bloomerangSetInt(query, req.Input, name); err != nil {
				return nil, err
			}
		}
		for _, name := range []string{"lastModified", "type", "orderBy", "orderDirection", "customFieldValue"} {
			bloomerangSetString(query, req.Input, name)
		}
		bloomerangSetBool(query, req.Input, "isFavorite")
		ids, err := bloomerangIDs(req.Input)
		if err != nil {
			return nil, err
		}
		if ids != "" {
			query.Set("id", ids)
		}
		payload, err := e.request(ctx, auth, secret, "/constituents", query, false)
		if err != nil {
			return nil, err
		}
		return bloomerangListResponse(payload, "Bloomerang constituents")
	case "bloomerang.search_constituents":
		search, err := providers.ProviderInputString(req.Input, "search")
		if err != nil {
			return nil, err
		}
		query := url.Values{"search": {search}}
		for _, name := range []string{"skip", "take"} {
			if err := bloomerangSetInt(query, req.Input, name); err != nil {
				return nil, err
			}
		}
		bloomerangSetString(query, req.Input, "type")
		payload, err := e.request(ctx, auth, secret, "/constituents/search", query, false)
		if err != nil {
			return nil, err
		}
		return bloomerangListResponse(payload, "Bloomerang constituent search")
	case "bloomerang.get_constituent":
		constituentID, ok, err := providers.ProviderOptionalInt(req.Input, "constituentId")
		if err != nil {
			return nil, err
		}
		if !ok || constituentID <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "constituentId must be a positive integer.")
		}
		payload, err := e.request(ctx, auth, secret, "/constituent/"+strconv.Itoa(constituentID), nil, false)
		if err != nil {
			return nil, err
		}
		constituent, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bloomerang constituent response was not an object.")
		}
		return map[string]any{"constituent": constituent}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the current user to prove the API key.
func (e *bloomerangExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Bloomerang", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, "/user/current", nil, true)
	if err != nil {
		return "", err
	}
	user, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Bloomerang current user response was not an object.")
	}
	if name := bloomerangOptionalString(user["Name"]); name != "" {
		return name, nil
	}
	if userName := bloomerangOptionalString(user["UserName"]); userName != "" {
		return userName, nil
	}

	return "bloomerang-api-key", nil
}

func (e *bloomerangExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bloomerang returned invalid JSON")
		}
	} else {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		return nil, bloomerangStatusError(status, payload, validate)
	}

	return payload, nil
}

func bloomerangStatusError(status int, payload any, validate bool) error {
	message := bloomerangErrorMessage(payload)
	if message == "" {
		message = "Bloomerang API request failed with status " + strconv.Itoa(status)
	}
	if validate && status != http.StatusTooManyRequests && status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func bloomerangErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, key := range []string{"Message", "message", "error"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}

func bloomerangListResponse(payload any, label string) (map[string]any, error) {
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response was not an object.", label)
	}
	fields := make(map[string]any, 5)
	for _, field := range []struct {
		source string
		output string
	}{
		{"Total", "total"},
		{"TotalFiltered", "totalFiltered"},
		{"Start", "start"},
		{"ResultCount", "resultCount"},
	} {
		value, err := bloomerangResponseInt(body[field.source], label+" "+field.source)
		if err != nil {
			return nil, err
		}
		fields[field.output] = value
	}
	records, err := bloomerangObjectArray(body["Results"], label+" Results")
	if err != nil {
		return nil, err
	}
	fields["records"] = records

	return fields, nil
}

func bloomerangResponseInt(value any, label string) (int, error) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s must be an integer", label)
	}

	return int(number), nil
}

func bloomerangObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", label)
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must contain objects", label)
		}
		objects = append(objects, object)
	}

	return objects, nil
}

func bloomerangSetInt(query url.Values, input map[string]any, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func bloomerangSetString(query url.Values, input map[string]any, name string) {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
		query.Set(name, value)
	}
}

func bloomerangSetBool(query url.Values, input map[string]any, name string) {
	if value, ok := input[name].(bool); ok {
		query.Set(name, strconv.FormatBool(value))
	}
}

func bloomerangIDs(input map[string]any) (string, error) {
	value, ok := input["ids"]
	if !ok || value == nil {
		return "", nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "ids must be an array.")
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		switch id := item.(type) {
		case int:
			parts = append(parts, strconv.Itoa(id))
		case float64:
			if id != math.Trunc(id) {
				return "", contract.Errorf(contract.ErrInvalidInput, "ids must contain integers.")
			}
			parts = append(parts, strconv.Itoa(int(id)))
		default:
			return "", contract.Errorf(contract.ErrInvalidInput, "ids must contain integers.")
		}
	}
	if len(parts) == 0 {
		return "", nil
	}

	return strings.Join(parts, "|"), nil
}

func bloomerangOptionalString(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

type bloomerangProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBloomerangProxy() *bloomerangProxy {
	return &bloomerangProxy{
		baseURL: bloomerangBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "X-API-KEY", apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *bloomerangProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Bloomerang")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bloomerang Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
