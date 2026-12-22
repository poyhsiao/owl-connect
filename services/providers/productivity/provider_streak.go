package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

// streakBaseURL is the Streak API root.
const streakBaseURL = "https://api.streak.com/api/v1"

// StreakExecutor implements the Streak read actions.
type StreakExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewStreakExecutor() *StreakExecutor {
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

func (e *StreakExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "streak.get_current_user", "streak.list_pipelines", "streak.get_pipeline", "streak.get_box":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Streak", providers.APIKeyBasic(":"))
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
		if sortBy := providers.ProviderOptionalString(req.Input, "sortBy"); sortBy != "" {
			query.Set("sortBy", sortBy)
		}
	case "streak.get_pipeline":
		key, err = providers.ProviderInputString(req.Input, "pipelineKey")
		if err != nil {
			return nil, err
		}
		path, output = "/pipelines/"+url.PathEscape(key), "pipeline"
	case "streak.get_box":
		key, err = providers.ProviderInputString(req.Input, "boxKey")
		if err != nil {
			return nil, err
		}
		path, output = "/boxes/"+url.PathEscape(key), "box"
	}

	requestURL := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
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
		return nil, providers.ProviderStatusError(status, streakErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}

	if output == "pipelines" {
		list, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Streak pipelines response must be an array.")
		}
		pipelines := make([]any, 0, len(list))
		for _, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Streak returned an invalid pipeline.")
			}
			pipelines = append(pipelines, record)
		}

		return map[string]any{"pipelines": pipelines, "raw": payload}, nil
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Streak returned an invalid %s response.", output)
	}

	return map[string]any{output: record, "raw": payload}, nil
}

// StreakIdentitySpec declares Streak's identity query; IdentityRunner owns the
// auth, call, classify, parse, extract and redact flow.
var StreakIdentitySpec = credentials.IdentitySpec{
	Label:           "Streak",
	Path:            "/users/me",
	Injection:       providers.APIKeyBasic(":"),
	ErrorMessage:    streakErrorMessage,
	IdentityFields:  []string{"userKey", "email"},
	InvalidResponse: "Streak returned an invalid user response.",
	MissingIdentity: "Streak returned a user without a userKey or email.",
}

// QueryIdentity resolves the Streak user of an API key. A key Streak rejects
// is contract.ErrCredentialInvalid; anything else stays a transient provider failure.
func (e *StreakExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client(), e.baseURL(), StreakIdentitySpec).QueryIdentity(ctx, credential)
}

func streakErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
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
