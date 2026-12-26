package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const enormailAPIBaseURL = "https://api.enormail.eu/api/1.0"

type enormailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEnormailExecutor() *enormailExecutor {
	return &enormailExecutor{client: http.DefaultClient, baseURL: enormailAPIBaseURL}
}

func (e *enormailExecutor) request(ctx context.Context, apiKey, endpoint string, query url.Values) (any, error) {
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))
	target := e.baseURL + "/" + endpoint + ".json"
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), authorization)
	}
	message := providers.ProviderJSONErrorMessage(raw, "message", "Message", "error")
	if status < 200 || status >= 300 {
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		text := "Enormail request failed."
		if message != "" {
			text = "Enormail HTTP " + itoa(status) + ": " + message
		}
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(providers.ProviderStatusError(status, text), apiKey), authorization)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Enormail returned invalid JSON (HTTP %d).", status), apiKey), authorization)
	}
	if message != "" {
		// A success status with an error message is still a provider failure.
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(&contract.RuntimeError{Code: "provider_error", Status: 502, Message: "Enormail HTTP " + itoa(status) + ": " + message}, apiKey), authorization)
	}

	return payload, nil
}

func itoa(status int) string {
	return providers.ProviderStringValue(float64(status))
}

func enormailResourceID(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "Invalid Enormail resource ID.")
	}

	return providers.JSEncode(value), nil
}

func (e *enormailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Enormail", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	input := req.Input

	var endpoint string
	var query url.Values
	switch req.ActionID {
	case "enormail.get_account":
		endpoint = "account"
	case "enormail.list_senders":
		endpoint = "account/senders"
	case "enormail.list_lists":
		endpoint = "lists"
		if page := providers.ProviderOptionalString(input, "page"); page != "" {
			query = url.Values{"page": {page}}
		}
	case "enormail.get_list":
		id, err := enormailResourceID(input, "listid")
		if err != nil {
			return nil, err
		}
		endpoint = "lists/" + id
	case "enormail.list_contacts":
		id, err := enormailResourceID(input, "listid")
		if err != nil {
			return nil, err
		}
		state := providers.ProviderOptionalString(input, "state")
		if state == "." || state == ".." || strings.Contains(state, "/") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Enormail state.")
		}
		endpoint = "contacts/" + id + "/" + providers.JSEncode(state)
		if page := providers.ProviderOptionalString(input, "page"); page != "" {
			query = url.Values{"page": {page}}
		}
	case "enormail.get_contact":
		id, err := enormailResourceID(input, "listid")
		if err != nil {
			return nil, err
		}
		endpoint = "contacts/" + id
		if email := providers.ProviderOptionalString(input, "email"); email != "" {
			query = url.Values{"email": {email}}
		}
	case "enormail.list_mailings":
		state := providers.ProviderOptionalString(input, "state")
		if state == "." || state == ".." || strings.Contains(state, "/") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Enormail state.")
		}
		endpoint = "mailings/" + providers.JSEncode(state)
		if page := providers.ProviderOptionalString(input, "page"); page != "" {
			query = url.Values{"page": {page}}
		}
	case "enormail.get_mailing_stats":
		id, err := enormailResourceID(input, "mailingid")
		if err != nil {
			return nil, err
		}
		endpoint = "mailings/" + id + "/stats"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Enormail action %q.", req.ActionID)
	}

	payload, err := e.request(ctx, apiKey, endpoint, query)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "enormail.list_senders" || req.ActionID == "enormail.list_lists" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Enormail returned an invalid collection.")
		}
		key := "lists"
		if req.ActionID == "enormail.list_senders" {
			key = "senders"
		}

		return map[string]any{key: items}, nil
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Enormail response is invalid.")
	}

	return payload, nil
}

type enormailProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEnormailProxy() *enormailProxy {
	return &enormailProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: enormailAPIBaseURL,
	}
}

func (p *enormailProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Enormail", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{"authorization": authorization, "accept": "application/json"}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), authorization)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(apiKey + ":"))
	body := providers.ProviderRedactKey(string(response.Body), apiKey)
	body = providers.ProviderRedactKey(body, encoded)
	response.Body = []byte(providers.ProviderRedactKey(body, authorization))

	return response, nil
}
