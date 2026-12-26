package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const chatraBaseURL = "https://app.chatra.io/api"

type chatraCredential struct {
	APIKey    string
	PublicKey string
}

// chatraExecutor implements the Chatra message, pushed message and client
// actions and the Chatra proxy.
type chatraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChatraExecutor() *chatraExecutor {
	return &chatraExecutor{client: http.DefaultClient, baseURL: chatraBaseURL}
}

type chatraRoute struct {
	method   string
	resource string
	idField  string
}

var chatraRoutes = map[string]chatraRoute{
	"send_message":          {method: http.MethodPost, resource: "messages"},
	"get_message":           {method: http.MethodGet, resource: "messages", idField: "id"},
	"update_message":        {method: http.MethodPut, resource: "messages", idField: "id"},
	"delete_message":        {method: http.MethodDelete, resource: "messages", idField: "id"},
	"send_pushed_message":   {method: http.MethodPost, resource: "pushedMessages"},
	"get_pushed_message":    {method: http.MethodGet, resource: "pushedMessages", idField: "id"},
	"update_pushed_message": {method: http.MethodPut, resource: "pushedMessages", idField: "id"},
	"delete_pushed_message": {method: http.MethodDelete, resource: "pushedMessages", idField: "id"},
	"get_client":            {method: http.MethodGet, resource: "clients", idField: "clientId"},
	"update_client":         {method: http.MethodPut, resource: "clients", idField: "clientId"},
}

func (e *chatraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readChatraCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(req.ActionID, "chatra.") {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	name := strings.TrimPrefix(req.ActionID, "chatra.")
	route, ok := chatraRoutes[name]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	values := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		values[key] = value
	}
	if err := chatraValidateAction(name, values); err != nil {
		return nil, err
	}
	suffix := ""
	if route.idField != "" {
		id, err := providers.ProviderInputString(values, route.idField)
		if err != nil {
			return nil, err
		}
		id = strings.TrimSpace(id)
		if id == "." || id == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid resource ID")
		}
		values[route.idField] = id
		suffix = url.PathEscape(id)
	}
	body := make(map[string]any, len(values))
	for key, value := range values {
		if key != route.idField {
			body[key] = value
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + route.resource + "/" + suffix
	call := providers.ProviderCall{
		Method: route.method,
		URL:    target,
		Headers: map[string]string{
			"accept":        "application/json",
			"content-type":  "application/json",
			"authorization": chatraAuthorization(credential),
		},
	}
	if route.method == http.MethodPost || route.method == http.MethodPut {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		payload = nil
	}
	if status < 200 || status >= 300 {
		message := ""
		if record, ok := payload.(map[string]any); ok {
			message, _ = record["message"].(string)
		}
		if strings.TrimSpace(message) == "" {
			message = fmt.Sprintf("Chatra request failed with HTTP %d", status)
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, credential.APIKey))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chatra returned a non-object response.")
	}

	return record, nil
}

// QueryIdentity checks the paired keys locally, matching Chatra's credential
// validation, which does not call the API.
func (e *chatraExecutor) QueryIdentity(_ context.Context, credentials string) (string, error) {
	if _, err := readChatraCredential(credentials); err != nil {
		return "", err
	}

	return "chatra:api_key", nil
}

func readChatraCredential(credentials string) (chatraCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Chatra")
	if err != nil {
		return chatraCredential{}, err
	}
	var extra struct {
		PublicKey string `json:"publicKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return chatraCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Chatra Connection credential must be JSON with an apiKey.")
	}
	publicKey := strings.TrimSpace(extra.PublicKey)
	if publicKey == "" {
		return chatraCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Chatra Connection credential needs publicKey.")
	}

	return chatraCredential{APIKey: apiKey, PublicKey: publicKey}, nil
}

func chatraAuthorization(credential chatraCredential) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.PublicKey+":"+credential.APIKey))
}

func chatraValidateAction(name string, input map[string]any) error {
	switch name {
	case "send_message":
		if _, err := providers.ProviderInputString(input, "clientId"); err != nil {
			return err
		}
		if _, err := providers.ProviderInputString(input, "text"); err != nil {
			return err
		}
		agentID := providers.ProviderOptionalString(input, "agentId")
		agentEmail := providers.ProviderOptionalString(input, "agentEmail")
		agentName := providers.ProviderOptionalString(input, "agentName")
		receivedFrom := providers.ProviderOptionalString(input, "receivedFrom")
		if agentID != "" {
			if agentEmail != "" || agentName != "" {
				return contract.Errorf(contract.ErrInvalidInput, "agentId cannot be combined with agentEmail or agentName.")
			}

			return nil
		}
		if agentEmail == "" || agentName == "" || receivedFrom == "" {
			return contract.Errorf(contract.ErrInvalidInput, "agentId or agentEmail, agentName and receivedFrom are required.")
		}
	case "send_pushed_message":
		if _, err := providers.ProviderInputString(input, "clientId"); err != nil {
			return err
		}
		if _, err := providers.ProviderInputString(input, "text"); err != nil {
			return err
		}
		if providers.ProviderOptionalString(input, "agentId") != "" && providers.ProviderOptionalString(input, "groupId") != "" {
			return contract.Errorf(contract.ErrInvalidInput, "agentId and groupId cannot be combined.")
		}
	case "update_client":
		if _, err := providers.ProviderInputString(input, "clientId"); err != nil {
			return err
		}
		if len(input) < 2 {
			return contract.Errorf(contract.ErrInvalidInput, "update_client needs clientId and at least one field to update.")
		}
	}

	return nil
}

type chatraProxy struct {
	executor *chatraExecutor
}

func NewChatraProxy() *chatraProxy {
	return &chatraProxy{executor: NewChatraExecutor()}
}

// Proxy forwards a caller request to Chatra with the paired keys as Basic auth.
func (p *chatraProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readChatraCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.baseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chatra Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{
				"accept":        "application/json",
				"content-type":  "application/json",
				"authorization": chatraAuthorization(credential),
			}
		},
	}

	return forward.Proxy(ctx, req)
}
