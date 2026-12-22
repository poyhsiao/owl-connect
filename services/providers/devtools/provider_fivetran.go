package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fivetranAPIBaseURL = "https://api.fivetran.com"

type fivetranCredential struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
}

// fivetranExecutor implements the Fivetran transformation, log service, and
// hybrid deployment agent read actions, the account identity query, and proxy.
type fivetranExecutor struct {
	client *http.Client
	apiURL string
}

func NewFivetranExecutor() *fivetranExecutor {
	return &fivetranExecutor{client: http.DefaultClient, apiURL: fivetranAPIBaseURL}
}

func (e *fivetranExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readFivetranCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "fivetran.list_transformation_projects":
		data, err := e.getData(ctx, credential, "/v1/transformation-projects", fivetranPaginationQuery(req.Input), "list transformation projects", false)
		if err != nil {
			return nil, err
		}
		items, nextCursor, err := fivetranPage(data, "transformation projects")
		if err != nil {
			return nil, err
		}
		return map[string]any{"projects": items, "nextCursor": nextCursor}, nil
	case "fivetran.get_transformation_project":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		data, err := e.getData(ctx, credential, "/v1/transformation-projects/"+url.PathEscape(projectID), nil, "get transformation project", false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": data}, nil
	case "fivetran.list_log_services":
		data, err := e.getData(ctx, credential, "/v1/external-logging", fivetranPaginationQuery(req.Input), "list log services", false)
		if err != nil {
			return nil, err
		}
		items, nextCursor, err := fivetranPage(data, "log services")
		if err != nil {
			return nil, err
		}
		return map[string]any{"logServices": items, "nextCursor": nextCursor}, nil
	case "fivetran.get_log_service":
		logID, err := providers.ProviderInputString(req.Input, "logId")
		if err != nil {
			return nil, err
		}
		data, err := e.getData(ctx, credential, "/v1/external-logging/"+url.PathEscape(logID), nil, "get log service", false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"logService": data}, nil
	case "fivetran.list_hybrid_deployment_agents":
		query := fivetranPaginationQuery(req.Input)
		if groupID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "groupId")); groupID != "" {
			query.Set("groupId", groupID)
		}
		data, err := e.getData(ctx, credential, "/v1/hybrid-deployment-agents", query, "list hybrid deployment agents", false)
		if err != nil {
			return nil, err
		}
		items, nextCursor, err := fivetranPage(data, "hybrid deployment agents")
		if err != nil {
			return nil, err
		}
		return map[string]any{"agents": items, "nextCursor": nextCursor}, nil
	case "fivetran.get_hybrid_deployment_agent":
		agentID, err := providers.ProviderInputString(req.Input, "agentId")
		if err != nil {
			return nil, err
		}
		data, err := e.getData(ctx, credential, "/v1/hybrid-deployment-agents/"+url.PathEscape(agentID), nil, "get hybrid deployment agent", false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"agent": data}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the account info to prove the key/secret pair works.
func (e *fivetranExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readFivetranCredential(credential)
	if err != nil {
		return "", err
	}
	data, err := e.getData(ctx, parsed, "/v1/account/info", nil, "validate credentials", true)
	if err != nil {
		return "", err
	}
	accountID, ok := data["account_id"].(string)
	if !ok || strings.TrimSpace(accountID) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Fivetran account_id is missing")
	}

	return accountID, nil
}

func readFivetranCredential(credentials string) (fivetranCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return fivetranCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Fivetran Connection credential is required.")
	}
	var credential fivetranCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return fivetranCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Fivetran Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APIKey == "" {
		return fivetranCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "apiKey is required")
	}
	if credential.APISecret == "" {
		return fivetranCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "apiSecret is required")
	}

	return credential, nil
}

func (e *fivetranExecutor) getData(ctx context.Context, credential fivetranCredential, path string, query url.Values, operation string, validate bool) (map[string]any, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.APIKey+":"+credential.APISecret)),
		},
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fivetran %s request failed: %s", operation, err)
	}
	payload, parseErr := fivetranPayload(raw)
	if status < 200 || status >= 300 {
		return nil, fivetranError(status, payload, operation, validate)
	}
	if parseErr != nil {
		return nil, parseErr
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fivetran %s returned an invalid data envelope.", operation)
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Fivetran %s returned an invalid data envelope.", operation)
	}

	return data, nil
}

func fivetranPayload(raw []byte) (any, error) {
	text := string(raw)
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text, contract.Errorf(contract.ErrProviderRequest, "Fivetran returned invalid JSON.")
	}

	return payload, nil
}

func fivetranError(status int, payload any, operation string, validate bool) error {
	message := fivetranErrorMessage(payload)
	if message == "" {
		message = "Fivetran " + operation + " failed with HTTP " + strconv.Itoa(status) + "."
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if validate && (status == 400 || status == 401 || status == 403 || status == 404) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func fivetranErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "code"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func fivetranPaginationQuery(input map[string]any) url.Values {
	query := url.Values{}
	if cursor := strings.TrimSpace(providers.ProviderOptionalString(input, "cursor")); cursor != "" {
		query.Set("cursor", cursor)
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.Itoa(limit))
	}

	return query
}

func fivetranPage(data map[string]any, resource string) ([]any, any, error) {
	items, ok := data["items"].([]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Fivetran %s response is missing the items array.", resource)
	}
	var nextCursor any
	if cursor, ok := data["next_cursor"].(string); ok {
		nextCursor = cursor
	}

	return items, nextCursor, nil
}

// fivetranProxy forwards caller requests to the Fivetran API with Basic auth,
// reusing the bounded generic proxy.
type fivetranProxy struct {
	executor *fivetranExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewFivetranProxy() *fivetranProxy {
	return &fivetranProxy{
		executor: NewFivetranExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Basic " + apiKey
			},
		},
	}
}

func (p *fivetranProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readFivetranCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": p.executor.apiURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.APIKey + ":" + credential.APISecret)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Fivetran Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
