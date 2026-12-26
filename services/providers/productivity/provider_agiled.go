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

const agiledBaseURL = "https://my.agiled.app/api/v1"

type agiledCredential struct {
	APIKey string
	Brand  string
}

type agiledExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAgiledExecutor() *agiledExecutor {
	return &agiledExecutor{client: http.DefaultClient, baseURL: agiledBaseURL}
}

func (e *agiledExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readAgiledCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	outputKey := ""
	kind := ""
	switch req.ActionID {
	case "agiled.list_contacts":
		path, outputKey, kind = "/contacts", "contacts", "list"
	case "agiled.get_contact":
		path, outputKey, kind = "/contact/", "contact", "object"
	case "agiled.create_contact":
		method, path, outputKey, kind = http.MethodPost, "/contacts", "contact", "object"
	case "agiled.update_contact":
		method, path, outputKey, kind = http.MethodPut, "/contacts/", "contact", "object"
	case "agiled.delete_contact":
		method, path, kind = http.MethodDelete, "/contacts/", "delete"
	case "agiled.list_projects":
		path, outputKey, kind = "/projects", "projects", "list"
	case "agiled.get_project":
		path, outputKey, kind = "/project/", "project", "object"
	case "agiled.create_project":
		method, path, outputKey, kind = http.MethodPost, "/projects", "project", "object"
	case "agiled.update_project":
		method, path, outputKey, kind = http.MethodPut, "/projects/", "project", "object"
	case "agiled.delete_project":
		method, path, kind = http.MethodDelete, "/projects/", "delete"
	case "agiled.list_tasks":
		path, outputKey, kind = "/tasks", "tasks", "list"
	case "agiled.get_task":
		path, outputKey, kind = "/task/", "task", "object"
	case "agiled.create_task":
		method, path, outputKey, kind = http.MethodPost, "/tasks", "task", "object"
	case "agiled.update_task":
		method, path, outputKey, kind = http.MethodPut, "/tasks/", "task", "object"
	case "agiled.delete_task":
		method, path, kind = http.MethodDelete, "/tasks/", "delete"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var body map[string]any
	if method == http.MethodPost || method == http.MethodPut {
		body = agiledOmitID(req.Input)
	}
	if strings.HasSuffix(path, "/") {
		id, err := agiledInputID(req.Input)
		if err != nil {
			return nil, err
		}
		path += strconv.Itoa(id)
	}

	payload, err := e.request(ctx, credential, method, path, body, false)
	if err != nil {
		return nil, err
	}

	switch kind {
	case "list":
		items, err := agiledDataArray(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{outputKey: items, "raw": payload}, nil
	case "object":
		item, err := agiledDataObject(payload, outputKey)
		if err != nil {
			return nil, err
		}
		return map[string]any{outputKey: item, "raw": payload}, nil
	default:
		return map[string]any{"deleted": true}, nil
	}
}

// QueryIdentity reads the account users to prove the token and brand pair.
func (e *agiledExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readAgiledCredential(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, parsed, http.MethodGet, "/users", nil, true)
	if err != nil {
		return "", err
	}
	users, err := agiledDataArray(payload)
	if err != nil {
		return "", err
	}
	host := ""
	if brand, err := url.Parse(parsed.Brand); err == nil {
		host = brand.Hostname()
	}
	if len(users) > 0 {
		if user, ok := users[0].(map[string]any); ok {
			if id, ok := user["id"].(float64); ok {
				return strconv.FormatInt(int64(id), 10), nil
			}
			if email, ok := user["email"].(string); ok && email != "" {
				return email, nil
			}
		}
	}

	return host, nil
}

func readAgiledCredential(credentials string) (agiledCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return agiledCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Agiled Connection credential is required.")
	}
	var raw struct {
		APIKey string `json:"apiKey"`
		Brand  string `json:"brand"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return agiledCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Agiled Connection credential must be a JSON object.")
	}
	apiKey := strings.TrimSpace(raw.APIKey)
	if apiKey == "" {
		return agiledCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "apiKey is required")
	}
	brand := strings.TrimSpace(raw.Brand)
	if brand == "" {
		return agiledCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "brand is required")
	}
	parsed, err := url.Parse(brand)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return agiledCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "brand must be an HTTPS URL")
	}

	return agiledCredential{APIKey: apiKey, Brand: parsed.Scheme + "://" + parsed.Host}, nil
}

func (e *agiledExecutor) request(ctx context.Context, credential agiledCredential, method, path string, body map[string]any, validate bool) (any, error) {
	target, err := url.Parse(strings.TrimRight(e.baseURL, "/") + path)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Agiled request URL is invalid.")
	}
	query := target.Query()
	query.Set("api_token", credential.APIKey)
	target.RawQuery = query.Encode()

	var bodyValue any
	if body != nil {
		bodyValue = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target.String(),
		Body:   bodyValue,
		Headers: map[string]string{
			"accept":       "application/json",
			"content-type": "application/json",
			"brand":        credential.Brand,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}

	var payload any
	if status != http.StatusNoContent && len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "agiled returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := agiledErrorMessage(payload)
		if message == "" {
			message = "agiled request failed with " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, credential.APIKey)
		switch {
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			if validate {
				return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			return nil, providers.ProviderStatusError(status, message)
		case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	return payload, nil
}

func agiledErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "errors"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func agiledDataArray(payload any) ([]any, error) {
	if items, ok := payload.([]any); ok {
		return items, nil
	}
	if record, ok := payload.(map[string]any); ok {
		if items, ok := record["data"].([]any); ok {
			return items, nil
		}
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "agiled returned invalid data response")
}

func agiledDataObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "agiled returned invalid %s response", label)
	}
	if data, present := record["data"]; present {
		object, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "agiled returned invalid %s response", label)
		}
		return object, nil
	}

	return record, nil
}

func agiledInputID(input map[string]any) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil {
		return 0, err
	}
	if !ok || id <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
	}

	return id, nil
}

func agiledOmitID(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if key == "id" {
			continue
		}
		body[key] = value
	}

	return body
}
