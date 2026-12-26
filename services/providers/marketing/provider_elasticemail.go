package marketing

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

const elasticemailAPIBaseURL = "https://api.elasticemail.com/v4"

type elasticemailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewElasticemailExecutor() *elasticemailExecutor {
	return &elasticemailExecutor{client: http.DefaultClient, baseURL: elasticemailAPIBaseURL}
}

func (e *elasticemailExecutor) request(ctx context.Context, apiKey, method, path string, query url.Values, body any) (any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: map[string]string{"X-ElasticEmail-ApiKey": apiKey},
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "Error", "Message", "message", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}

	return providers.ProviderJSONValue(raw)
}

func elasticemailPageQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"limit", "offset"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			if value < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", name)
			}
			query.Set(name, strconv.Itoa(value))
		}
	}

	return query, nil
}

func elasticemailContactBody(input map[string]any) (map[string]any, error) {
	email, err := providers.ProviderInputString(input, "email")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"Email": email}
	for name, field := range map[string]string{"status": "Status", "firstName": "FirstName", "lastName": "LastName"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			body[field] = value
		}
	}
	if custom, ok, err := providers.ProviderObject(input, "customFields"); err != nil {
		return nil, err
	} else if ok {
		body["CustomFields"] = custom
	}
	if consent, ok, err := providers.ProviderObject(input, "consent"); err != nil {
		return nil, err
	} else if ok {
		nested := map[string]any{}
		for name, field := range map[string]string{"consentIp": "ConsentIP", "consentDate": "ConsentDate", "consentTracking": "ConsentTracking"} {
			if value := providers.ProviderOptionalString(consent, name); value != "" {
				nested[field] = value
			}
		}
		body["Consent"] = nested
	}

	return body, nil
}

func elasticemailRequiredEmails(input map[string]any) ([]string, error) {
	emails, ok, err := providers.ProviderStringList(input, "emails")
	if err != nil {
		return nil, err
	}
	if !ok || len(emails) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "emails must be a non-empty array of strings.")
	}

	return emails, nil
}

func (e *elasticemailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Elastic Email", providers.APIKeyHeader("X-ElasticEmail-ApiKey", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	input := req.Input
	method := http.MethodGet
	var path string
	var query url.Values
	var body any
	noContent := false

	switch req.ActionID {
	case "elasticemail.list_contacts", "elasticemail.list_lists":
		query, err = elasticemailPageQuery(input)
		if err != nil {
			return nil, err
		}
		path = "/contacts"
		if req.ActionID == "elasticemail.list_lists" {
			path = "/lists"
		}
	case "elasticemail.get_contact", "elasticemail.delete_contact", "elasticemail.update_contact":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(email)
		if req.ActionID == "elasticemail.delete_contact" {
			method, noContent = http.MethodDelete, true
		} else if req.ActionID == "elasticemail.update_contact" {
			method = http.MethodPut
			body = map[string]any{}
			for name, field := range map[string]string{"firstName": "FirstName", "lastName": "LastName"} {
				if value := providers.ProviderOptionalString(input, name); value != "" {
					body.(map[string]any)[field] = value
				}
			}
			if custom, ok, err := providers.ProviderObject(input, "customFields"); err != nil {
				return nil, err
			} else if ok {
				body.(map[string]any)["CustomFields"] = custom
			}
		}
	case "elasticemail.add_contacts":
		items, ok := input["contacts"].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contacts must be an array of contact objects.")
		}
		contacts := make([]map[string]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contacts must contain objects.")
			}
			contact, err := elasticemailContactBody(record)
			if err != nil {
				return nil, err
			}
			contacts = append(contacts, contact)
		}
		method, path, body = http.MethodPost, "/contacts", contacts
		if names, ok, err := providers.ProviderStringList(input, "listNames"); err != nil {
			return nil, err
		} else if ok {
			query = url.Values{}
			for _, name := range names {
				query.Add("listnames", name)
			}
		}
	case "elasticemail.get_list", "elasticemail.delete_list", "elasticemail.update_list":
		name, err := providers.ProviderInputString(input, "listName")
		if err != nil {
			return nil, err
		}
		path = "/lists/" + providers.JSEncode(name)
		if req.ActionID == "elasticemail.delete_list" {
			method, noContent = http.MethodDelete, true
		} else if req.ActionID == "elasticemail.update_list" {
			method = http.MethodPut
			body = map[string]any{}
			if value := providers.ProviderOptionalString(input, "newListName"); value != "" {
				body.(map[string]any)["NewListName"] = value
			}
			if value, ok, err := providers.ProviderOptionalBool(input, "allowUnsubscribe"); err != nil {
				return nil, err
			} else if ok {
				body.(map[string]any)["AllowUnsubscribe"] = value
			}
		}
	case "elasticemail.create_list":
		name, err := providers.ProviderInputString(input, "listName")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"ListName": name}
		if value, ok, err := providers.ProviderOptionalBool(input, "allowUnsubscribe"); err != nil {
			return nil, err
		} else if ok {
			body.(map[string]any)["AllowUnsubscribe"] = value
		}
		if emails, ok, err := providers.ProviderStringList(input, "emails"); err != nil {
			return nil, err
		} else if ok {
			body.(map[string]any)["Emails"] = emails
		}
		method, path = http.MethodPost, "/lists"
	case "elasticemail.list_contacts_in_list", "elasticemail.add_contacts_to_list", "elasticemail.remove_contacts_from_list":
		name, err := providers.ProviderInputString(input, "listName")
		if err != nil {
			return nil, err
		}
		path = "/lists/" + providers.JSEncode(name) + "/contacts"
		switch req.ActionID {
		case "elasticemail.list_contacts_in_list":
			query, err = elasticemailPageQuery(input)
			if err != nil {
				return nil, err
			}
		case "elasticemail.add_contacts_to_list":
			emails, err := elasticemailRequiredEmails(input)
			if err != nil {
				return nil, err
			}
			method, body = http.MethodPost, map[string]any{"Emails": emails}
		case "elasticemail.remove_contacts_from_list":
			emails, err := elasticemailRequiredEmails(input)
			if err != nil {
				return nil, err
			}
			path += "/remove"
			method, noContent = http.MethodPost, true
			body = map[string]any{"Emails": emails}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Elastic Email action %q.", req.ActionID)
	}

	result, err := e.request(ctx, apiKey, method, path, query, body)
	if err != nil {
		return nil, err
	}
	if noContent {
		return map[string]any{"success": true}, nil
	}
	if result == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Elastic Email returned an empty response body.")
	}

	return result, nil
}

type elasticemailProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewElasticemailProxy() *elasticemailProxy {
	return &elasticemailProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: elasticemailAPIBaseURL,
	}
}

func (p *elasticemailProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Elastic Email", providers.APIKeyHeader("X-ElasticEmail-ApiKey", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{"X-ElasticEmail-ApiKey": apiKey}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
