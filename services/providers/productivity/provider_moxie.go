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

var moxieActions = map[string]struct {
	path, key string
}{
	"moxie.list_clients":         {path: "action/clients/list", key: "clients"},
	"moxie.search_clients":       {path: "action/clients/search", key: "clients"},
	"moxie.search_contacts":      {path: "action/contacts/search", key: "contacts"},
	"moxie.search_projects":      {path: "action/projects/search", key: "projects"},
	"moxie.list_pipeline_stages": {path: "action/pipelineStages/list", key: "stages"},
	"moxie.list_task_stages":     {path: "action/taskStages/list", key: "stages"},
}

type moxieCredential struct {
	apiKey  string
	baseURL string
	secret  string
}

type moxieExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMoxieExecutor() *moxieExecutor {
	return &moxieExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *moxieExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := moxieActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	cred, err := e.parseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + action.path
	if query := providers.ProviderOptionalString(req.Input, "query"); query != "" {
		target += "?query=" + providers.JSEncode(query)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "x-api-key": cred.apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, cred.secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, cred.secret)
	}
	if status < 200 || status >= 300 {
		message := moxieErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, cred.secret)), cred.secret)
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, providers.ProviderRedactError(
			contract.Errorf(contract.ErrProviderRequest, "Moxie %s response must be an array.", action.key), cred.secret,
		)
	}

	return map[string]any{action.key: items}, nil
}

func (e *moxieExecutor) parseCredential(credentials string) (moxieCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return moxieCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Moxie Connection has no api_key credential.")
	}
	var raw struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return moxieCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Moxie Connection credential must be JSON with apiKey and baseUrl.")
	}
	apiKey := strings.TrimSpace(raw.APIKey)
	baseURL := strings.TrimSpace(raw.BaseURL)
	if apiKey == "" || baseURL == "" {
		return moxieCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Moxie Connection credential needs apiKey and baseUrl.")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Scheme != "https" && !(parsed.Scheme == "http" && e.AllowPrivateNetwork)) {
		return moxieCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Moxie Connection baseUrl must be a valid HTTPS URL without credentials, query or fragment.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return moxieCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Moxie Connection baseUrl must not target a private address.")
		}
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/"

	return moxieCredential{apiKey: apiKey, baseURL: parsed.String(), secret: apiKey}, nil
}

func moxieErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if message := providers.ProviderOptionalString(object, key); message != "" {
				return message
			}
		}
	}

	return "Moxie request failed with status " + strconv.Itoa(status)
}
