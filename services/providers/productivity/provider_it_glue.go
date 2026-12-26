package productivity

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

var itGlueRegionURLs = map[string]string{
	"us": "https://api.itglue.com",
	"eu": "https://api.eu.itglue.com",
	"au": "https://api.au.itglue.com",
}

type itGlueExecutor struct {
	client  *http.Client
	baseURL string
}

func NewITGlueExecutor() *itGlueExecutor {
	return &itGlueExecutor{client: http.DefaultClient}
}

func (e *itGlueExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey string `json:"apiKey"`
		Region string `json:"region"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The IT Glue Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The IT Glue Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The IT Glue Connection credential needs an apiKey.")
	}
	region := strings.ToLower(strings.TrimSpace(credential.Region))
	if region == "" {
		region = "us"
	}
	baseURL, ok := itGlueRegionURLs[region]
	if !ok {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The IT Glue Connection region must be us, eu, or au.")
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	action := strings.TrimPrefix(req.ActionID, "it_glue.")
	query := url.Values{}
	path, listKey, itemKey := "", "", ""
	switch action {
	case "list_organizations":
		path, listKey = "/organizations", "organizations"
		itGlueSetQuery(query, req.Input, map[string]string{
			"sort": "sort", "include": "include", "name": "filter[name]",
			"organizationTypeId":   "filter[organization_type_id]",
			"organizationStatusId": "filter[organization_status_id]",
			"primary":              "filter[primary]", "createdAtRange": "filter[created_at]",
			"updatedAtRange": "filter[updated_at]",
		})
		itGluePagination(query, req.Input)
	case "get_organization":
		id, err := itGluePathID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, itemKey = "/organizations/"+providers.JSEncode(id), "organization"
		itGlueSetQuery(query, req.Input, map[string]string{"include": "include"})
	case "list_users":
		path, listKey = "/users", "users"
		itGlueSetQuery(query, req.Input, map[string]string{
			"sort": "sort", "name": "filter[name]", "email": "filter[email]", "roleName": "filter[role_name]",
		})
		itGluePagination(query, req.Input)
	case "get_user":
		id, err := itGluePathID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, itemKey = "/users/"+providers.JSEncode(id), "user"
	case "list_configurations":
		if _, _, err := itGlueOptionalPathID(req.Input, "organizationId"); err != nil {
			return nil, err
		}
		path, listKey = "/configurations", "configurations"
		itGlueSetQuery(query, req.Input, map[string]string{
			"sort": "sort", "include": "include", "organizationId": "filter[organization_id]",
			"name": "filter[name]", "serialNumber": "filter[serial_number]", "assetTag": "filter[asset_tag]",
			"configurationTypeId":   "filter[configuration_type_id]",
			"configurationStatusId": "filter[configuration_status_id]",
			"archived":              "filter[archived]",
		})
		itGluePagination(query, req.Input)
	case "get_configuration":
		id, err := itGluePathID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, itemKey = "/configurations/"+providers.JSEncode(id), "configuration"
		if orgID, ok, err := itGlueOptionalPathID(req.Input, "organizationId"); err != nil {
			return nil, err
		} else if ok {
			path = "/organizations/" + providers.JSEncode(orgID) + "/relationships/configurations/" + providers.JSEncode(id)
		}
		itGlueSetQuery(query, req.Input, map[string]string{"include": "include"})
	case "list_contacts":
		if _, _, err := itGlueOptionalPathID(req.Input, "organizationId"); err != nil {
			return nil, err
		}
		path, listKey = "/contacts", "contacts"
		itGlueSetQuery(query, req.Input, map[string]string{
			"sort": "sort", "include": "include", "organizationId": "filter[organization_id]",
			"firstName": "filter[first_name]", "lastName": "filter[last_name]", "title": "filter[title]",
			"contactTypeId": "filter[contact_type_id]", "important": "filter[important]",
			"primaryEmail": "filter[primary_email]",
		})
		itGluePagination(query, req.Input)
	case "get_contact":
		id, err := itGluePathID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, itemKey = "/contacts/"+providers.JSEncode(id), "contact"
		if orgID, ok, err := itGlueOptionalPathID(req.Input, "organizationId"); err != nil {
			return nil, err
		} else if ok {
			path = "/organizations/" + providers.JSEncode(orgID) + "/relationships/contacts/" + providers.JSEncode(id)
		}
		itGlueSetQuery(query, req.Input, map[string]string{"include": "include"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: requestURL,
		Headers: map[string]string{
			"x-api-key": apiKey, "accept": "application/vnd.api+json", "content-type": "application/vnd.api+json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	envelope, err := providers.ProviderJSONObject(raw, "IT Glue")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := itGlueErrorMessage(envelope)
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	out := map[string]any{
		"meta": envelope["meta"], "links": envelope["links"], "raw": envelope,
	}
	if listKey != "" {
		data, ok := envelope["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "IT Glue response is missing %s.", listKey)
		}
		out[listKey] = data
	} else {
		data, ok := envelope["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "IT Glue response is missing %s.", itemKey)
		}
		out[itemKey] = data
	}

	return out, nil
}

func itGlueErrorMessage(object map[string]any) string {
	if errors, ok := object["errors"].([]any); ok {
		for _, item := range errors {
			if record, ok := item.(map[string]any); ok {
				for _, field := range []string{"detail", "title", "message"} {
					if text := providers.ProviderStringOrEmpty(record[field]); text != "" {
						return text
					}
				}
			}
		}
	}
	if text := providers.ProviderStringOrEmpty(object["message"]); text != "" {
		return text
	}
	return providers.ProviderStringOrEmpty(object["error"])
}

func itGluePathID(input map[string]any, name string) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || value <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return strconv.Itoa(value), nil
}

func itGlueOptionalPathID(input map[string]any, name string) (string, bool, error) {
	value, exists := input[name]
	if !exists || value == nil || value == "" {
		return "", false, nil
	}
	id, err := itGluePathID(input, name)
	return id, err == nil, err
}

func itGluePagination(query url.Values, input map[string]any) {
	itGlueSetQuery(query, input, map[string]string{"pageNumber": "page[number]", "pageSize": "page[size]"})
}

func itGlueSetQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value, exists := input[inputKey]
		if !exists || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(queryKey, typed)
			}
		case bool, float64:
			query.Set(queryKey, providers.ProviderStringValue(typed))
		case []any:
			parts := []string{}
			for _, item := range typed {
				if text, ok := item.(string); ok && text != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				query.Set(queryKey, strings.Join(parts, ","))
			}
		}
	}
}
