package knowledge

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

const cochraneAPIBaseURL = "https://archie.cochrane.org"

type cochraneCredential struct {
	AuthMethod  string `json:"authMethod"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	BearerToken string `json:"bearerToken"`
}

// cochraneExecutor implements the Cochrane Review Document API actions, the
// author identity query, and the Cochrane proxy.
type cochraneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCochraneExecutor() *cochraneExecutor {
	return &cochraneExecutor{client: http.DefaultClient, baseURL: cochraneAPIBaseURL}
}

func (e *cochraneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readCochraneCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	reviewID, err := providers.ProviderInputString(req.Input, "reviewId")
	if err != nil {
		return nil, err
	}
	base := "/rest/reviews/" + url.PathEscape(reviewID)

	switch req.ActionID {
	case "cochrane.get_review_metadata":
		payload, err := e.request(ctx, credential, base+"/metadata", false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"metadata": payload}, nil
	case "cochrane.list_review_versions":
		payload, err := e.request(ctx, credential, base+"/versions", false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"versions": payload}, nil
	case "cochrane.get_review_roles":
		payload, err := e.request(ctx, credential, base+"/roles", false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"roles": payload}, nil
	case "cochrane.list_review_translations":
		version := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "version"))
		if _, present := req.Input["version"]; present && version == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Cochrane version cannot be empty.")
		}
		path := base
		if version != "" {
			path += "/" + url.PathEscape(version)
		}
		payload, err := e.request(ctx, credential, path+"/translations", false)
		if err != nil {
			return nil, err
		}
		records, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cochrane translations response is not an array.")
		}
		for _, record := range records {
			if _, ok := record.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Cochrane translations response contains a non-object.")
			}
		}
		return map[string]any{"translations": records}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity lists the caller's unpublished reviews to prove the credential
// works. Cochrane exposes no account identity there.
func (e *cochraneExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readCochraneCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, parsed, "/rest/reviews?myRole=Author&published=false", true); err != nil {
		return "", err
	}

	return "", nil
}

func readCochraneCredential(credentials string) (cochraneCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return cochraneCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Cochrane Connection credential is required.")
	}
	var credential cochraneCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return cochraneCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Cochrane Connection credential must be a JSON object.")
	}
	credential.AuthMethod = strings.ToLower(strings.TrimSpace(credential.AuthMethod))
	credential.Username = strings.TrimSpace(credential.Username)
	credential.BearerToken = strings.TrimSpace(credential.BearerToken)
	switch credential.AuthMethod {
	case "bearer":
		if credential.BearerToken == "" {
			return cochraneCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Cochrane bearerToken is required.")
		}
	case "basic":
		if credential.Username == "" || credential.Password == "" {
			return cochraneCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Cochrane username and password are required for Basic authentication.")
		}
	default:
		return cochraneCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Cochrane authMethod must be basic or bearer.")
	}

	return credential, nil
}

func cochraneAuthorization(credential cochraneCredential) string {
	if credential.AuthMethod == "bearer" {
		return "Bearer " + credential.BearerToken
	}

	return "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Username+":"+credential.Password))
}

func (e *cochraneExecutor) request(ctx context.Context, credential cochraneCredential, path string, validate bool) (any, error) {
	accept := "application/json"
	if validate {
		accept = "application/xml;charset=utf-8"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path,
		Headers: map[string]string{
			"accept":        accept,
			"authorization": cochraneAuthorization(credential),
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := "Cochrane request failed with status " + strconv.Itoa(status) + "."
		if status == http.StatusUnauthorized && validate {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		if status == http.StatusTooManyRequests {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if validate {
		return nil, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cochrane returned invalid JSON.")
	}

	return payload, nil
}

// cochraneProxy forwards caller requests to the Cochrane API with the stored
// Basic or Bearer authorization, reusing the bounded generic proxy.
type cochraneProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewCochraneProxy() *cochraneProxy {
	return &cochraneProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			if strings.HasPrefix(apiKey, "basic:") {
				return "Authorization", "Basic " + strings.TrimPrefix(apiKey, "basic:")
			}
			return "Authorization", "Bearer " + apiKey
		},
	}}
}

func (p *cochraneProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readCochraneCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	apiKey := credential.BearerToken
	if credential.AuthMethod == "basic" {
		apiKey = "basic:" + base64.StdEncoding.EncodeToString([]byte(credential.Username+":"+credential.Password))
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": cochraneAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cochrane Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
