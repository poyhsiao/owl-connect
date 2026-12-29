package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const neetodeskAPIBaseURL = "https://%s.neetodesk.com/api/external/v2"

var neetodeskSubdomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`)

type neetodeskCredential struct {
	APIKey    string `json:"apiKey"`
	Subdomain string `json:"subdomain"`
	baseURL   string
}

type neetodeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNeetodeskExecutor() *neetodeskExecutor {
	return &neetodeskExecutor{client: http.DefaultClient}
}

var neetodeskActionNames = map[string]bool{
	"neetodesk.create_comment":    true,
	"neetodesk.create_ticket":     true,
	"neetodesk.get_ticket":        true,
	"neetodesk.list_comments":     true,
	"neetodesk.list_team_members": true,
	"neetodesk.list_tickets":      true,
	"neetodesk.update_ticket":     true,
}

func (e *neetodeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !neetodeskActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "neetodesk.list_tickets":
		path = "/tickets"
		query = neetodeskQuery(req.Input)
	case "neetodesk.get_ticket":
		ticketID, err := providers.ProviderInputString(req.Input, "ticket_id")
		if err != nil {
			return nil, err
		}
		path = "/tickets/" + providers.JSEncode(ticketID)
	case "neetodesk.create_ticket":
		method, path, body = http.MethodPost, "/tickets", neetodeskCopyBody(req.Input)
	case "neetodesk.update_ticket":
		ticketID, err := providers.ProviderInputString(req.Input, "ticket_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/tickets/"+providers.JSEncode(ticketID)
		body = neetodeskCopyBody(req.Input)
		delete(body, "ticket_id")
	case "neetodesk.list_comments":
		ticketID, err := providers.ProviderInputString(req.Input, "ticket_id")
		if err != nil {
			return nil, err
		}
		path = "/tickets/" + providers.JSEncode(ticketID) + "/comments"
		query = neetodeskQuery(neetodeskPick(req.Input, "page_number", "page_size"))
	case "neetodesk.create_comment":
		ticketID, err := providers.ProviderInputString(req.Input, "ticket_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/tickets/"+providers.JSEncode(ticketID)+"/comments"
		body = neetodeskCopyBody(req.Input)
		delete(body, "ticket_id")
	case "neetodesk.list_team_members":
		path = "/team-members"
		query = neetodeskQuery(req.Input)
	}

	target := credential.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"X-Api-Key": credential.APIKey}
	var requestBody any
	if body != nil {
		headers["content-type"] = "application/json"
		requestBody = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: requestBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status >= 400 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, neetodeskErrorMessage(raw)), credential.APIKey)
	}

	payload, err := providers.ProviderJSONObject(raw, "NeetoDesk")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	return payload, nil
}

func (e *neetodeskExecutor) readCredential(credentials string) (neetodeskCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return neetodeskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The NeetoDesk Connection credential is required.")
	}
	var credential neetodeskCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return neetodeskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The NeetoDesk Connection credential must be JSON.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	subdomain := strings.ToLower(strings.TrimSpace(credential.Subdomain))
	if credential.APIKey == "" {
		return neetodeskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The NeetoDesk Connection credential needs an apiKey.")
	}
	if len(subdomain) > 63 || !neetodeskSubdomainPattern.MatchString(subdomain) {
		return neetodeskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The NeetoDesk Connection credential needs a valid subdomain.")
	}
	credential.baseURL = e.baseURL
	if credential.baseURL == "" {
		credential.baseURL = "https://" + subdomain + ".neetodesk.com/api/external/v2"
		_ = neetodeskAPIBaseURL
	}
	return credential, nil
}

func neetodeskQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range input {
		switch v := value.(type) {
		case string:
			if v != "" {
				query.Set(key, v)
			}
		case float64:
			query.Set(key, providers.ProviderStringValue(v))
		case int:
			query.Set(key, strconv.Itoa(v))
		case bool:
			query.Set(key, providers.ProviderStringValue(v))
		}
	}
	return query
}

func neetodeskCopyBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		body[key] = value
	}
	return body
}

func neetodeskPick(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok {
			out[key] = value
		}
	}
	return out
}

func neetodeskErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "NeetoDesk")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	if message, ok := object["error"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	return ""
}
