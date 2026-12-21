package services

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// streakBaseURL is the Streak API root.
const streakBaseURL = "https://api.streak.com/api/v1"

// StreakExecutor implements the Streak read actions.
type StreakExecutor struct {
	Client  *http.Client
	BaseURL string
}

func newStreakExecutor() *StreakExecutor {
	return &StreakExecutor{Client: http.DefaultClient, BaseURL: streakBaseURL}
}

func (e *StreakExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return streakBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *StreakExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *StreakExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "streak.get_current_user", "streak.list_pipelines", "streak.get_pipeline", "streak.get_box":
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Streak", apiKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	path := "/users/me"
	query := url.Values{}
	key := ""
	output := "user"
	switch req.ActionID {
	case "streak.list_pipelines":
		path, output = "/pipelines", "pipelines"
		if sortBy := providerOptionalString(req.Input, "sortBy"); sortBy != "" {
			query.Set("sortBy", sortBy)
		}
	case "streak.get_pipeline":
		key, err = providerInputString(req.Input, "pipelineKey")
		if err != nil {
			return nil, err
		}
		path, output = "/pipelines/"+url.PathEscape(key), "pipeline"
	case "streak.get_box":
		key, err = providerInputString(req.Input, "boxKey")
		if err != nil {
			return nil, err
		}
		path, output = "/boxes/"+url.PathEscape(key), "box"
	}

	requestURL := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method: http.MethodGet,
		URL:    requestURL,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, streakErrorMessage(raw))
	}

	payload, err := providerJSONValue(raw)
	if err != nil {
		return nil, err
	}

	if output == "pipelines" {
		list, ok := payload.([]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "Streak pipelines response must be an array.")
		}
		pipelines := make([]any, 0, len(list))
		for _, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, runtimeErr(ErrProviderRequest, "Streak returned an invalid pipeline.")
			}
			pipelines = append(pipelines, record)
		}

		return map[string]any{"pipelines": pipelines, "raw": payload}, nil
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Streak returned an invalid %s response.", output)
	}

	return map[string]any{output: record, "raw": payload}, nil
}

// QueryIdentity resolves the Streak user of an API key. A key Streak rejects
// is ErrCredentialInvalid; anything else stays a transient provider failure.
func (e *StreakExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	key, err := providerAPIKey(credential, "Streak", true)
	if err != nil {
		return "", err
	}
	auth, err := resolveAPIKey(credential, "Streak", apiKeyBasic(":"))
	if err != nil {
		return "", err
	}
	raw, status, err := doProviderCall(ctx, e.client(), providerCall{
		Method:  http.MethodGet,
		URL:     e.baseURL() + "/users/me",
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return "", providerRedactError(err, key)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", runtimeErr(ErrCredentialInvalid, "Streak rejected the API key: %s", providerRedactKey(streakErrorMessage(raw), key))
	}
	if status < 200 || status >= 300 {
		return "", providerRedactError(providerStatusError(status, streakErrorMessage(raw)), key)
	}
	payload, err := providerJSONValue(raw)
	if err != nil {
		return "", err
	}
	user, ok := payload.(map[string]any)
	if !ok {
		return "", runtimeErr(ErrProviderRequest, "Streak returned an invalid user response.")
	}
	for _, field := range []string{"userKey", "email"} {
		if value, ok := user[field].(string); ok && strings.TrimSpace(value) != "" {
			return value, nil
		}
	}

	return "", runtimeErr(ErrProviderRequest, "Streak returned a user without a userKey or email.")
}

func streakErrorMessage(raw []byte) string {
	payload, err := providerJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "errorMessage"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
