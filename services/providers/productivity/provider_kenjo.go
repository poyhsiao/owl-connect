package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	kenjoBaseURL        = "https://api.kenjo.io/api/v1"
	kenjoSandboxBaseURL = "https://sandbox-api.kenjo.io/api/v1"
)

type kenjoCredential struct {
	APIKey      string         `json:"apiKey"`
	Environment string         `json:"environment"`
	Values      map[string]any `json:"values"`
	Metadata    map[string]any `json:"metadata"`
}

type kenjoRoute struct {
	method string
	path   string
	list   bool
}

var kenjoRoutes = map[string]kenjoRoute{
	"kenjo.list_companies":   {method: http.MethodGet, path: "/companies", list: true},
	"kenjo.list_departments": {method: http.MethodGet, path: "/departments", list: true},
	"kenjo.list_calendars":   {method: http.MethodGet, path: "/calendars", list: true},
	"kenjo.list_offices":     {method: http.MethodGet, path: "/offices", list: true},
	"kenjo.get_office":       {method: http.MethodGet, path: "/offices"},
	"kenjo.create_office":    {method: http.MethodPost, path: "/offices"},
	"kenjo.update_office":    {method: http.MethodPut, path: "/offices"},
	"kenjo.delete_office":    {method: http.MethodDelete, path: "/offices"},
}

// kenjoExecutor implements the Kenjo directory and office actions.
type kenjoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKenjoExecutor() *kenjoExecutor {
	return &kenjoExecutor{client: http.DefaultClient, baseURL: kenjoBaseURL}
}

func (e *kenjoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := kenjoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := kenjoParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := kenjoResolveBaseURL(credential.Environment, e.baseURL)
	if baseURL == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Kenjo environment must be production or sandbox.")
	}

	id, fields, err := kenjoActionInput(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	if id == "." || id == ".." {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid office ID.")
	}

	target := strings.TrimRight(baseURL, "/") + route.path
	query := url.Values{}
	if id != "" {
		target += "/" + providers.JSEncode(id)
	}
	if route.list {
		for key, value := range fields {
			query.Set(key, kenjoScalar(value))
		}
		if encoded := query.Encode(); encoded != "" {
			target += "?" + encoded
		}
	}

	token, err := e.login(ctx, baseURL, credential.APIKey)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json"}
	var body any
	if route.method == http.MethodPost || route.method == http.MethodPut {
		body = fields
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, kenjoRedact(err, credential.APIKey, token)
	}
	if status < 200 || status >= 300 {
		return nil, kenjoStatusError(raw, status, credential.APIKey, token)
	}
	if route.method == http.MethodDelete {
		return map[string]any{"deleted": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, kenjoRedact(err, credential.APIKey, token)
	}
	if route.list {
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kenjo list response is not an array.")
		}
		return map[string]any{"items": items}, nil
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kenjo office response is not an object.")
	}

	return map[string]any{"office": payload}, nil
}

func (e *kenjoExecutor) login(ctx context.Context, baseURL, apiKey string) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(baseURL, "/") + "/auth/login",
		Body:    map[string]any{"apiKey": apiKey},
		Headers: map[string]string{"Accept": "application/json", "Content-Type": "application/json"},
	})
	if err != nil {
		return "", kenjoRedact(err, apiKey, "")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return "", kenjoRedact(err, apiKey, "")
	}
	if status < 200 || status >= 300 {
		return "", kenjoStatusError(raw, status, apiKey, "")
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return "", providers.ProviderStatusError(http.StatusBadGateway, "Kenjo response is not valid JSON.")
	}
	text, _ := object["token"].(string)
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "Bearer ") {
		text = strings.TrimSpace(strings.TrimPrefix(text, "Bearer "))
	}
	if text == "" || text == "Bearer" {
		return "", providers.ProviderStatusError(http.StatusBadGateway, "Kenjo access token is missing.")
	}

	return text, nil
}

func kenjoParseCredential(credentials string) (kenjoCredential, error) {
	var credential kenjoCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Kenjo Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.APIKey) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Kenjo Connection credential needs an apiKey.")
	}
	if credential.Environment == "" {
		credential.Environment = kenjoNested(credential.Values, "environment")
	}
	if credential.Environment == "" {
		credential.Environment = kenjoNested(credential.Metadata, "environment")
	}

	return credential, nil
}

func kenjoNested(record map[string]any, key string) string {
	text, _ := record[key].(string)
	return strings.TrimSpace(text)
}

func kenjoResolveBaseURL(environment, defaultBase string) string {
	if defaultBase != kenjoBaseURL {
		return defaultBase
	}
	switch strings.TrimSpace(environment) {
	case "", "production":
		return kenjoBaseURL
	case "sandbox":
		return kenjoSandboxBaseURL
	default:
		return ""
	}
}

func kenjoActionInput(action string, input map[string]any) (string, map[string]any, error) {
	fields := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			fields[key] = value
		}
	}
	id, _ := fields["id"].(string)
	delete(fields, "id")

	switch action {
	case "kenjo.create_office":
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return "", nil, err
		}
		if _, err := providers.ProviderInputString(input, "companyId"); err != nil {
			return "", nil, err
		}
		if _, err := providers.ProviderInputString(input, "calendarId"); err != nil {
			return "", nil, err
		}
	case "kenjo.update_office":
		if id == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "id must be a non-empty string.")
		}
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return "", nil, err
		}
	case "kenjo.get_office", "kenjo.delete_office":
		if id == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "id must be a non-empty string.")
		}
	}

	return id, fields, nil
}

func kenjoScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return providers.ProviderStringValue(value)
	}
}

func kenjoStatusError(raw []byte, status int, apiKey, token string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			message, _ = object["message"].(string)
		}
	}
	if message == "" {
		message = "Kenjo request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, kenjoRedactMessage(message, apiKey, token))
}

func kenjoRedact(err error, apiKey, token string) error {
	return providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), token)
}

func kenjoRedactMessage(message, apiKey, token string) string {
	return providers.ProviderRedactKey(providers.ProviderRedactKey(message, apiKey), token)
}
