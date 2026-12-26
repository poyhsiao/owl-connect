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

const emailoctopusAPIBaseURL = "https://emailoctopus.com/api/1.6"

type emailoctopusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEmailoctopusExecutor() *emailoctopusExecutor {
	return &emailoctopusExecutor{client: http.DefaultClient, baseURL: emailoctopusAPIBaseURL}
}

func (e *emailoctopusExecutor) request(ctx context.Context, apiKey, method, path string, query url.Values, body map[string]any) (map[string]any, error) {
	params := url.Values{}
	if method == http.MethodGet || method == http.MethodDelete {
		params.Set("api_key", apiKey)
	}
	for key, values := range query {
		params[key] = values
	}
	endpoint := e.baseURL + path
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	var payload any
	if body != nil {
		payload = make(map[string]any, len(body)+1)
		for key, value := range body {
			payload.(map[string]any)[key] = value
		}
		payload.(map[string]any)["api_key"] = apiKey
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: payload,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	record, err := providers.ProviderJSONObject(raw, "EmailOctopus")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return record, nil
}

func emailoctopusPageQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"page", "limit"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			if value < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
			}
			query.Set(name, strconv.Itoa(value))
		}
	}

	return query, nil
}

func (e *emailoctopusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "EmailOctopus", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	apiKey := auth.QueryValue
	input := req.Input

	switch req.ActionID {
	case "emailoctopus.list_lists", "emailoctopus.list_campaigns":
		query, err := emailoctopusPageQuery(input)
		if err != nil {
			return nil, err
		}
		path := "/lists"
		key := "lists"
		if req.ActionID == "emailoctopus.list_campaigns" {
			path, key = "/campaigns", "campaigns"
		}
		record, err := e.request(ctx, apiKey, http.MethodGet, path, query, nil)
		if err != nil {
			return nil, err
		}
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailOctopus response is missing data.")
		}
		result := map[string]any{key: items}
		if paging, ok := record["paging"]; ok {
			result["paging"] = paging
		}

		return result, nil
	case "emailoctopus.get_list":
		id, err := providers.ProviderInputString(input, "list_id")
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, apiKey, http.MethodGet, "/lists/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"list": record}, nil
	case "emailoctopus.list_list_contacts":
		id, err := providers.ProviderInputString(input, "list_id")
		if err != nil {
			return nil, err
		}
		query, err := emailoctopusPageQuery(input)
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, apiKey, http.MethodGet, "/lists/"+providers.JSEncode(id)+"/contacts", query, nil)
		if err != nil {
			return nil, err
		}
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailOctopus response is missing data.")
		}
		result := map[string]any{"contacts": items}
		if paging, ok := record["paging"]; ok {
			result["paging"] = paging
		}

		return result, nil
	case "emailoctopus.get_list_contact", "emailoctopus.delete_list_contact", "emailoctopus.update_list_contact":
		listID, err := providers.ProviderInputString(input, "list_id")
		if err != nil {
			return nil, err
		}
		contactID, err := providers.ProviderInputString(input, "contact_id")
		if err != nil {
			return nil, err
		}
		path := "/lists/" + providers.JSEncode(listID) + "/contacts/" + providers.JSEncode(contactID)
		if req.ActionID == "emailoctopus.delete_list_contact" {
			if _, err := e.request(ctx, apiKey, http.MethodDelete, path, nil, nil); err != nil {
				return nil, err
			}

			return map[string]any{"success": true}, nil
		}
		if req.ActionID == "emailoctopus.get_list_contact" {
			record, err := e.request(ctx, apiKey, http.MethodGet, path, nil, nil)
			if err != nil {
				return nil, err
			}

			return map[string]any{"contact": record}, nil
		}
		body := map[string]any{}
		for name, field := range map[string]string{"email_address": "email_address", "status": "status"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				body[field] = value
			}
		}
		if fields, ok, err := providers.ProviderObject(input, "fields"); err != nil {
			return nil, err
		} else if ok {
			body["fields"] = fields
		}
		if tags, ok := input["tags"]; ok {
			body["tags"] = tags
		}
		record, err := e.request(ctx, apiKey, http.MethodPut, path, nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": record}, nil
	case "emailoctopus.create_list_contact":
		listID, err := providers.ProviderInputString(input, "list_id")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(input, "email_address")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"email_address": email}
		if fields, ok, err := providers.ProviderObject(input, "fields"); err != nil {
			return nil, err
		} else if ok {
			body["fields"] = fields
		}
		if tags, ok, err := providers.ProviderStringList(input, "tags"); err != nil {
			return nil, err
		} else if ok {
			body["tags"] = tags
		}
		if status := providers.ProviderOptionalString(input, "status"); status != "" {
			body["status"] = status
		}
		record, err := e.request(ctx, apiKey, http.MethodPost, "/lists/"+providers.JSEncode(listID)+"/contacts", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": record}, nil
	case "emailoctopus.get_campaign":
		id, err := providers.ProviderInputString(input, "campaign_id")
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, apiKey, http.MethodGet, "/campaigns/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"campaign": record}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown EmailOctopus action %q.", req.ActionID)
	}
}

type emailoctopusProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEmailoctopusProxy() *emailoctopusProxy {
	return &emailoctopusProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: emailoctopusAPIBaseURL,
	}
}

func (p *emailoctopusProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "EmailOctopus", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	apiKey := auth.QueryValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string { return map[string]string{"accept": "application/json"} }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	if req.Query == nil {
		req.Query = map[string][]string{}
	}
	req.Query["api_key"] = []string{apiKey}
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
