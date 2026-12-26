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

const checklyBaseURL = "https://api.checklyhq.com"

type checklyCredential struct {
	APIKey    string `json:"apiKey"`
	AccountID string `json:"accountId"`
}

// checklyExecutor implements the Checkly account, check, status and result
// read actions.
type checklyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChecklyExecutor() *checklyExecutor {
	return &checklyExecutor{client: http.DefaultClient, baseURL: checklyBaseURL}
}

func (e *checklyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readChecklyCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "checkly.get_current_account":
		payload, err := e.request(ctx, credential, "/v1/accounts/me", nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"account": payload}, nil
	case "checkly.list_checks":
		return e.list(ctx, credential, "/v1/checks", checklyQuery(req.Input, []string{
			"limit", "page", "apiCheckUrlFilterPattern", "tag", "checkType", "search", "status", "applyGroupSettings",
		}), "checks", "checkly checks response")
	case "checkly.get_check":
		checkID, err := providers.ProviderInputString(req.Input, "checkId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v1/checks/"+url.PathEscape(checkID), checklyQuery(req.Input, []string{
			"includeDependencies", "applyGroupSettings",
		}))
		if err != nil {
			return nil, err
		}

		return map[string]any{"check": payload}, nil
	case "checkly.list_check_statuses":
		return e.list(ctx, credential, "/v1/check-statuses", nil, "statuses", "checkly check statuses response")
	case "checkly.get_check_status":
		checkID, err := providers.ProviderInputString(req.Input, "checkId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v1/check-statuses/"+url.PathEscape(checkID), nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "checkly check status response must be an object")
		}

		return map[string]any{"status": record}, nil
	case "checkly.list_check_results":
		checkID, err := providers.ProviderInputString(req.Input, "checkId")
		if err != nil {
			return nil, err
		}
		return e.list(ctx, credential, "/v1/check-results/"+url.PathEscape(checkID), checklyQuery(req.Input, []string{
			"limit", "page", "from", "to", "location", "checkType", "hasFailures", "resultType",
		}), "results", "checkly check results response")
	case "checkly.get_check_result":
		checkID, err := providers.ProviderInputString(req.Input, "checkId")
		if err != nil {
			return nil, err
		}
		resultID, err := providers.ProviderInputString(req.Input, "checkResultId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v1/check-results/"+url.PathEscape(checkID)+"/"+url.PathEscape(resultID), nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "checkly check result response must be an object")
		}

		return map[string]any{"result": record}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the account attached to the API key to prove the
// credential works.
func (e *checklyExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	credential, err := readChecklyCredential(credentials)
	if err != nil {
		return "", err
	}
	// /v1/accounts/me resolves the account from the x-checkly-account header,
	// so the returned id identifies the connected account, not a separate user.
	payload, status, err := e.call(ctx, credential, "/v1/accounts/me", nil)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "%s", providers.ProviderRedactKey(checklyErrorMessage(payload, status), credential.APIKey))
	}
	if status < 200 || status >= 300 {
		return "", providers.ProviderStatusError(status, providers.ProviderRedactKey(checklyErrorMessage(payload, status), credential.APIKey))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "checkly account response must be an object")
	}
	if id, ok := record["id"].(string); ok && strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id), nil
	}

	return credential.AccountID, nil
}

func readChecklyCredential(credentials string) (checklyCredential, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(credentials, "Checkly", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return checklyCredential{}, err
	}
	var stored struct {
		AccountID string `json:"accountId"`
	}
	if err := json.Unmarshal([]byte(credentials), &stored); err != nil {
		return checklyCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Checkly Connection credential must be a JSON object.")
	}
	accountID := strings.TrimSpace(stored.AccountID)
	if accountID == "" {
		return checklyCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "accountId is required")
	}

	return checklyCredential{APIKey: apiKey, AccountID: accountID}, nil
}

func (e *checklyExecutor) list(ctx context.Context, credential checklyCredential, path string, query url.Values, field, label string) (any, error) {
	payload, err := e.request(ctx, credential, path, query)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an array", label)
	}

	return map[string]any{field: items}, nil
}

func (e *checklyExecutor) request(ctx context.Context, credential checklyCredential, path string, query url.Values) (any, error) {
	payload, status, err := e.call(ctx, credential, path, query)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(checklyErrorMessage(payload, status), credential.APIKey)
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func (e *checklyExecutor) call(ctx context.Context, credential checklyCredential, path string, query url.Values) (any, int, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"authorization":     "Bearer " + credential.APIKey,
			"x-checkly-account": credential.AccountID,
		},
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, status, err
	}

	return payload, status, nil
}

func checklyQuery(input map[string]any, keys []string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				if item == nil {
					continue
				}
				if text, ok := item.(string); ok && text == "" {
					continue
				}
				query.Add(key, checklyQueryValue(item))
			}
		default:
			text := checklyQueryValue(typed)
			if text == "" {
				continue
			}
			query.Add(key, text)
		}
	}

	return query
}

func checklyQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return fmt.Sprint(typed)
	}
}

// checklyProxy forwards caller requests to the Checkly API with the
// connection's API key and account header, reusing the bounded generic proxy.
type checklyProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewChecklyProxy() *checklyProxy {
	return &checklyProxy{
		baseURL: checklyBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "authorization", "Bearer " + apiKey
			},
		},
	}
}

func (p *checklyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readChecklyCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	for name := range req.Headers {
		if strings.EqualFold(strings.TrimSpace(name), "x-checkly-account") {
			delete(req.Headers, name)
		}
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Checkly Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := *p.forward
	forward.Headers = func(string) map[string]string {
		return map[string]string{"x-checkly-account": credential.AccountID, "accept": "application/json"}
	}

	return forward.Proxy(ctx, req)
}

func checklyErrorMessage(payload any, status int) string {
	switch typed := payload.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return strings.TrimSpace(typed)
		}
	case map[string]any:
		for _, field := range []string{"message", "error"} {
			if text, ok := typed[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if errors, ok := typed["errors"].([]any); ok {
			for _, item := range errors {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}

	return fmt.Sprintf("checkly request failed with status %d", status)
}
