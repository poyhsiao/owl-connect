package marketing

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

const gatherupAPIBaseURL = "https://app.gatherup.com/api/v2"

type gatherupCredential struct {
	APIKey   string `json:"apiKey"`
	ClientID string `json:"clientId"`
}

// gatherupExecutor implements the GatherUp read actions, the /test credential
// identity query, and the GatherUp proxy.
type gatherupExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGatherupExecutor() *gatherupExecutor {
	return &gatherupExecutor{client: http.DefaultClient, baseURL: gatherupAPIBaseURL}
}

func (e *gatherupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readGatherupCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	if err := gatherupCommonQuery(req.Input, query); err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "gatherup.list_businesses":
		path = "/businesses/get"
		if err := gatherupOptionalPositive(req.Input, query, "page", "limit"); err != nil {
			return nil, err
		}
		if include, ok := req.Input["includeDeletedBusinesses"].(bool); ok {
			query.Set("includeDeletedBusinesses", gatherupFlag(include))
		}
	case "gatherup.get_business":
		path = "/business/get"
		if err := gatherupRequiredPositive(req.Input, query, "businessId"); err != nil {
			return nil, err
		}
	case "gatherup.list_customers":
		path = "/customers/get"
		if err := gatherupOptionalPositive(req.Input, query, "businessId", "customerId", "page"); err != nil {
			return nil, err
		}
		for _, name := range []string{"customId", "jobId", "email"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
				query.Set(name, value)
			}
		}
		for _, name := range []string{"subscription", "showHistory"} {
			if flag, ok := req.Input[name].(bool); ok {
				query.Set(name, gatherupFlag(flag))
			}
		}
	case "gatherup.get_customer":
		path = "/customer/get"
		if err := gatherupRequiredPositive(req.Input, query, "customerId"); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return e.request(ctx, credential, path, query, false)
}

// QueryIdentity calls /test to prove the credential works. GatherUp exposes no
// account identity there, so the account id stays empty.
func (e *gatherupExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readGatherupCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, parsed, "/test", url.Values{}, true); err != nil {
		return "", err
	}

	return "", nil
}

func readGatherupCredential(credentials string) (gatherupCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return gatherupCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The GatherUp Connection credential is required.")
	}
	var credential gatherupCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return gatherupCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The GatherUp Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	if credential.APIKey == "" || credential.ClientID == "" {
		return gatherupCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The GatherUp Connection credential needs apiKey and clientId.")
	}

	return credential, nil
}

func (e *gatherupExecutor) request(ctx context.Context, credential gatherupCredential, path string, query url.Values, validate bool) (any, error) {
	query.Set("clientId", credential.ClientID)
	target := e.baseURL + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": "Bearer " + credential.APIKey},
	})
	if err != nil {
		return nil, err
	}
	payload := gatherupPayload(raw)
	if status < 200 || status >= 300 {
		return nil, gatherupError(status, payload, validate)
	}

	return payload, nil
}

// gatherupPayload decodes JSON, keeps non-JSON text verbatim, and maps an
// empty body to nil.
func gatherupPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text
	}

	return payload
}

func gatherupError(status int, payload any, validate bool) error {
	message := gatherupErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("GatherUp request failed with status %d.", status)
	}
	if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func gatherupErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"errorMessage", "message", "error"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func gatherupCommonQuery(input map[string]any, query url.Values) error {
	if agent, ok, err := providers.ProviderOptionalInt(input, "agent"); err != nil {
		return err
	} else if ok {
		if agent < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "agent must be greater than zero.")
		}
		query.Set("agent", strconv.Itoa(agent))
	}

	return nil
}

func gatherupOptionalPositive(input map[string]any, query url.Values, names ...string) error {
	for _, name := range names {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if value < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be greater than zero.", name)
		}
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func gatherupRequiredPositive(input map[string]any, query url.Values, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	if value < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be greater than zero.", name)
	}
	query.Set(name, strconv.Itoa(value))

	return nil
}

func gatherupFlag(value bool) string {
	if value {
		return "1"
	}

	return "0"
}

// gatherupProxy forwards caller requests to the GatherUp API with the stored
// Bearer token and clientId, reusing the bounded generic proxy.
type gatherupProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewGatherupProxy() *gatherupProxy {
	return &gatherupProxy{forward: providers.NewHTTPProxyExecutor(), baseURL: gatherupAPIBaseURL}
}

func (p *gatherupProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readGatherupCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("clientId", credential.ClientID)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The GatherUp Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
