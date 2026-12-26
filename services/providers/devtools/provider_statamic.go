package devtools

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const statamicAPIBaseURL = "https://statamic.com/api/v1"

type statamicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStatamicExecutor() *statamicExecutor {
	return &statamicExecutor{client: http.DefaultClient, baseURL: statamicAPIBaseURL}
}

func (e *statamicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Statamic", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, "/sites"
	var body any
	switch req.ActionID {
	case "statamic.list_sites":
	case "statamic.create_site", "statamic.update_site":
		if _, hasDomain := input["domain"]; hasDomain {
			if _, hasDomains := input["domains"]; hasDomains {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Provide either domain or domains, not both.")
			}
		}
		payload := map[string]any{}
		if name := providers.ProviderOptionalString(input, "name"); name != "" {
			payload["name"] = name
		}
		if domain := providers.ProviderOptionalString(input, "domain"); domain != "" {
			payload["domain"] = domain
		}
		if _, present := input["domains"]; present {
			domains, err := providers.ProviderInputStrings(input, "domains")
			if err != nil {
				return nil, err
			}
			payload["domains"] = domains
		}
		if req.ActionID == "statamic.create_site" {
			method = http.MethodPost
		} else {
			key, err := providers.ProviderInputString(input, "key")
			if err != nil {
				return nil, err
			}
			method, path = http.MethodPatch, "/sites/"+url.PathEscape(key)
			if len(payload) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of name, domain, or domains.")
			}
		}
		body = payload
	case "statamic.delete_site":
		key, err := providers.ProviderInputString(input, "key")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/sites/"+url.PathEscape(key)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{"authorization": "Bearer " + apiKey, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = "Statamic request failed with " + http.StatusText(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	record, err := providers.ProviderJSONObject(raw, "Statamic response")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "statamic.list_sites":
		items, _ := record["data"].([]any)
		sites := make([]any, 0, len(items))
		for _, item := range items {
			site, _ := item.(map[string]any)
			sites = append(sites, statamicNormalizeSite(site))
		}
		return map[string]any{"sites": sites}, nil
	case "statamic.create_site", "statamic.update_site":
		site, _ := record["data"].(map[string]any)
		return map[string]any{"site": statamicNormalizeSite(site)}, nil
	default:
		message, _ := record["message"].(string)
		if message == "" {
			message = "Site deleted."
		}
		return map[string]any{"message": message}, nil
	}
}

func statamicNormalizeSite(site map[string]any) map[string]any {
	if site == nil {
		site = map[string]any{}
	}
	name, _ := site["name"].(string)
	key, _ := site["key"].(string)
	domains, _ := site["domains"].([]any)
	if domains == nil {
		domains = []any{}
	}
	createdAt, _ := site["created_at"].(string)
	return map[string]any{"name": name, "key": key, "domains": domains, "createdAt": createdAt, "raw": site}
}
