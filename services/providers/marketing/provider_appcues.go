package marketing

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

const (
	appcuesBaseURL   = "https://api.appcues.com"
	appcuesEUBASEURL = "https://api.eu.appcues.com"
)

type appcuesCredential struct {
	APISecret string `json:"apiSecret"`
	AccountID string `json:"accountId"`
	Region    string `json:"region"`
}

// appcuesExecutor implements the Appcues Flow 2.0 and tag actions.
type appcuesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAppcuesExecutor() *appcuesExecutor {
	return &appcuesExecutor{client: http.DefaultClient}
}

func (e *appcuesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, credential, err := appcuesCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}

	var path string
	var method string
	wrap := ""
	switch req.ActionID {
	case "appcues.list_flows":
		path, method, wrap = "flows-v2", http.MethodGet, "flows"
	case "appcues.get_flow":
		id, err := providers.ProviderInputString(req.Input, "flow_id")
		if err != nil {
			return nil, err
		}
		path, method = "flows-v2/"+url.PathEscape(id), http.MethodGet
	case "appcues.publish_flow":
		id, err := providers.ProviderInputString(req.Input, "flow_id")
		if err != nil {
			return nil, err
		}
		path, method = "flows-v2/"+url.PathEscape(id)+"/publish", http.MethodPost
	case "appcues.unpublish_flow":
		id, err := providers.ProviderInputString(req.Input, "flow_id")
		if err != nil {
			return nil, err
		}
		path, method = "flows-v2/"+url.PathEscape(id)+"/unpublish", http.MethodPost
	case "appcues.list_tags":
		path, method, wrap = "tags", http.MethodGet, "tags"
	case "appcues.get_tag":
		id, err := providers.ProviderInputString(req.Input, "tag_id")
		if err != nil {
			return nil, err
		}
		path, method = "tags/"+url.PathEscape(id), http.MethodGet
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = appcuesBaseURL
		if credential.Region == "eu" {
			baseURL = appcuesEUBASEURL
		}
	}
	target := strings.TrimRight(baseURL, "/") + "/v2/accounts/" + url.PathEscape(credential.AccountID) + "/" + path
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"+credential.APISecret))
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APISecret), apiKey)
	}
	payload := appcuesPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "Appcues request failed with "+strconv.Itoa(status))
	}
	if wrap != "" {
		return map[string]any{wrap: payload}, nil
	}

	return payload, nil
}

func appcuesCredentials(credentials string) (string, appcuesCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Appcues")
	if err != nil {
		return "", appcuesCredential{}, err
	}
	var credential appcuesCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", appcuesCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcues Connection credential must be JSON with an apiKey.")
	}
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	credential.AccountID = strings.TrimSpace(credential.AccountID)
	credential.Region = strings.ToLower(strings.TrimSpace(credential.Region))
	if credential.Region == "" {
		credential.Region = "us"
	}
	if credential.APISecret == "" {
		return "", appcuesCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcues Connection credential needs an apiSecret.")
	}
	if credential.AccountID == "" {
		return "", appcuesCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcues Connection credential needs an accountId.")
	}
	if credential.Region != "us" && credential.Region != "eu" {
		return "", appcuesCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcues Connection credential region must be us or eu.")
	}

	return apiKey, credential, nil
}

func appcuesPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}

	return payload
}

// appcuesProxy forwards caller requests to the Appcues API with the stored
// key/secret pair.
type appcuesProxy struct{}

func NewAppcuesProxy() *appcuesProxy {
	return &appcuesProxy{}
}

func (p *appcuesProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, credential, err := appcuesCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) {
		return "Authorization", "Basic " + apiKey
	}
	forward.Headers = func(string) map[string]string {
		return map[string]string{
			"accept":     "application/json",
			"user-agent": providers.ProviderUserAgent,
		}
	}
	baseURL := appcuesBaseURL
	if credential.Region == "eu" {
		baseURL = appcuesEUBASEURL
	}
	// Forward the encoded Basic credential so HTTPProxyExecutor redacts the sent authorization.
	encoded := base64.StdEncoding.EncodeToString([]byte(apiKey + ":" + credential.APISecret))
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": encoded})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Appcues Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return forward.Proxy(ctx, req)
}
