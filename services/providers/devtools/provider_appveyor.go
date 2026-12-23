package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const appveyorBaseURL = "https://ci.appveyor.com"

type appveyorCredential struct {
	APIKey      string `json:"apiKey"`
	AccountName string `json:"accountName"`
}

// appveyorExecutor implements the AppVeyor project, environment, team and
// build artifact read actions.
type appveyorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAppveyorExecutor() *appveyorExecutor {
	return &appveyorExecutor{client: http.DefaultClient, baseURL: appveyorBaseURL}
}

func (e *appveyorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := appveyorReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	accountName := credential.AccountName
	if value := providers.ProviderOptionalString(req.Input, "accountName"); strings.TrimSpace(value) != "" {
		accountName = strings.TrimSpace(value)
	}

	switch req.ActionID {
	case "appveyor.get_projects", "appveyor.get_environments", "appveyor.get_users", "appveyor.get_roles":
		name := strings.TrimPrefix(req.ActionID, "appveyor.get_")
		payload, err := e.get(ctx, credential.APIKey, accountName, "/"+name)
		if err != nil {
			return nil, err
		}
		items := appveyorArrayPayload(payload)
		return map[string]any{name: items, "count": len(items)}, nil
	case "appveyor.get_role":
		roleID, ok, err := providers.ProviderOptionalInt(req.Input, "roleId")
		if err != nil {
			return nil, err
		}
		if !ok || roleID <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "roleId must be a positive integer.")
		}
		payload, err := e.get(ctx, credential.APIKey, accountName, "/roles/"+strconv.Itoa(roleID))
		if err != nil {
			return nil, err
		}
		role, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AppVeyor returned a non-object role response.")
		}
		return map[string]any{"role": role}, nil
	case "appveyor.get_build_artifacts":
		jobID, err := providers.ProviderInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, credential.APIKey, accountName, "/buildjobs/"+url.PathEscape(jobID)+"/artifacts")
		if err != nil {
			return nil, err
		}
		artifacts := appveyorArrayPayload(payload)
		return map[string]any{"artifacts": artifacts, "count": len(artifacts)}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *appveyorExecutor) get(ctx context.Context, apiKey, accountName, path string) (any, error) {
	target := e.baseURL + "/api"
	if strings.TrimSpace(accountName) != "" {
		target += "/account/" + url.PathEscape(strings.TrimSpace(accountName))
	}
	target += path

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"Authorization": "Bearer " + apiKey,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := appveyorPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(appveyorErrorMessage(payload, status), apiKey)
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func appveyorReadCredential(credentials string) (appveyorCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return appveyorCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The AppVeyor Connection has no api_key credential.")
	}
	var credential appveyorCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return appveyorCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The AppVeyor Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.AccountName = strings.TrimSpace(credential.AccountName)
	if credential.APIKey == "" {
		return appveyorCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The AppVeyor Connection credential needs an apiKey.")
	}

	return credential, nil
}

func appveyorPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AppVeyor returned invalid JSON.")
	}

	return payload, nil
}

func appveyorArrayPayload(payload any) []map[string]any {
	var raw []any
	switch typed := payload.(type) {
	case []any:
		raw = typed
	case map[string]any:
		for _, key := range []string{"projects", "environments", "users", "roles", "artifacts"} {
			if items, ok := typed[key].([]any); ok {
				raw = items
				break
			}
		}
	}
	result := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if record, ok := item.(map[string]any); ok {
			result = append(result, record)
		} else {
			result = append(result, map[string]any{})
		}
	}

	return result
}

func appveyorErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "Message", "error", "Error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("AppVeyor request failed with HTTP %d.", status)
}
