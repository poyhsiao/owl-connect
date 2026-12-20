package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	keenableBaseURL  = "https://api.keenable.ai"
	keenableAppTitle = "OpenConnector"
)

// keenableExecutor implements the Keenable web search and page fetch actions.
// The public endpoints work without a key; a Connection API key switches to
// the keyed endpoints and raises the upstream rate limits.
type keenableExecutor struct {
	client  *http.Client
	baseURL string
}

func newKeenableExecutor() *keenableExecutor {
	return &keenableExecutor{client: http.DefaultClient, baseURL: keenableBaseURL}
}

func (e *keenableExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	apiKey, err := keenableAPIKey(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "keenable.search":
		return e.search(ctx, req.Input, apiKey)
	case "keenable.fetch":
		return e.fetch(ctx, req.Input, apiKey)
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// keenableAPIKey reads the optional api_key Connection credential.
func keenableAPIKey(credentials string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", nil
	}

	var credential struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", runtimeErr(ErrCredentialInvalid, "The Keenable Connection credential must be JSON with an apiKey.")
	}

	return credential.APIKey, nil
}

func (e *keenableExecutor) search(ctx context.Context, input map[string]any, apiKey string) (any, error) {
	if _, err := providerInputString(input, "query"); err != nil {
		return nil, err
	}
	if mode := providerOptionalString(input, "mode"); mode != "" && mode != "pro" && mode != "realtime" {
		return nil, runtimeErr(ErrInvalidInput, "mode must be pro or realtime.")
	}
	if value, ok, err := providerOptionalInt(input, "max_results"); err != nil {
		return nil, err
	} else if ok && (value < 1 || value > 50) {
		return nil, runtimeErr(ErrInvalidInput, "max_results must be between 1 and 50.")
	}
	if value, ok, err := providerOptionalInt(input, "snippet_max_length"); err != nil {
		return nil, err
	} else if ok && (value < 180 || value > 10000) {
		return nil, runtimeErr(ErrInvalidInput, "snippet_max_length must be between 180 and 10000.")
	}

	path := "/v1/search/public"
	if apiKey != "" {
		path = "/v1/search"
	}

	return e.request(ctx, http.MethodPost, path, "", input, apiKey)
}

func (e *keenableExecutor) fetch(ctx context.Context, input map[string]any, apiKey string) (any, error) {
	if _, err := providerInputString(input, "url"); err != nil {
		return nil, err
	}
	if value, ok, err := providerOptionalInt(input, "max_chars"); err != nil {
		return nil, err
	} else if ok && value < 1 {
		return nil, runtimeErr(ErrInvalidInput, "max_chars must be a positive integer.")
	}
	if prompt := providerOptionalString(input, "prompt"); utf8.RuneCountInString(prompt) > 2000 {
		return nil, runtimeErr(ErrInvalidInput, "prompt must be at most 2000 characters.")
	}
	if _, _, err := keenableOptionalBool(input, "live"); err != nil {
		return nil, err
	}

	query := url.Values{}
	for name, value := range input {
		if value == nil {
			continue
		}
		query.Set(name, keenableQueryValue(value))
	}

	path := "/v1/fetch/public"
	if apiKey != "" {
		path = "/v1/fetch"
	}

	return e.request(ctx, http.MethodGet, path, query.Encode(), nil, apiKey)
}

func (e *keenableExecutor) request(ctx context.Context, method, path, query string, body any, apiKey string) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if query != "" {
		target += "?" + query
	}
	headers := map[string]string{"x-keenable-title": keenableAppTitle}
	if apiKey != "" {
		headers["X-API-Key"] = apiKey
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, keenableStatusError(raw, status)
	}

	return providerJSONObject(raw, "Keenable response")
}

func keenableStatusError(raw []byte, status int) error {
	message := ""
	if value, err := providerJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, field := range []string{"message", "error"} {
				if text, _ := object[field].(string); text != "" {
					message = text
					break
				}
			}
		}
	}
	if message == "" {
		message = fmt.Sprintf("Keenable request failed with HTTP %d", status)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		status = http.StatusBadGateway
	}

	return providerStatusError(status, message)
}

func keenableOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, runtimeErr(ErrInvalidInput, "%s must be a boolean.", name)
	}
}

// keenableQueryValue stringifies a fetch parameter the way the upstream
// executor does before putting it in the query string.
func keenableQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return fmt.Sprint(value)
	}
}
