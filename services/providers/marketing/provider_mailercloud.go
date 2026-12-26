package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const mailercloudBaseURL = "https://cloudapi.mailercloud.com/v1"

var mailercloudContactBodyKeys = []string{
	"email", "list_id", "first_name", "middle_name", "last_name", "phone", "city", "state",
	"country", "postal_code", "company_name", "job_title", "department", "industry", "salary",
	"lead_source", "contact_type", "tags", "custom_fields",
}

type mailercloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailercloudExecutor() *mailercloudExecutor {
	return &mailercloudExecutor{client: http.DefaultClient, baseURL: mailercloudBaseURL}
}

func (e *mailercloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mailercloud", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	var path string
	switch req.ActionID {
	case "mailercloud.create_contact":
		call.Method, path = http.MethodPost, "/contacts"
		call.Body = providers.ProviderPickMap(req.Input, mailercloudContactBodyKeys...)
	case "mailercloud.create_list":
		call.Method, path = http.MethodPost, "/list"
		call.Body = providers.ProviderPickMap(req.Input, "name", "list_type")
	case "mailercloud.list_contact_properties":
		call.Method, path = http.MethodPost, "/contact/property/search"
		call.Body = providers.ProviderPickMap(req.Input, "page", "limit", "search", "type")
	case "mailercloud.create_contact_property":
		call.Method, path = http.MethodPost, "/contact/property"
		call.Body = providers.ProviderPickMap(req.Input, "name", "type", "description")
	case "mailercloud.update_contact_property":
		propertyID, err := providers.ProviderInputString(req.Input, "property_id")
		if err != nil {
			return nil, err
		}
		call.Method, path = http.MethodPatch, "/contact/property/"+providers.JSEncode(propertyID)
		call.Body = providers.ProviderPickMap(req.Input, "name", "description")
	case "mailercloud.delete_contact_property":
		propertyID, err := providers.ProviderInputString(req.Input, "property_id")
		if err != nil {
			return nil, err
		}
		call.Method, path = http.MethodDelete, "/contact/property/"+providers.JSEncode(propertyID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.URL = e.baseURL + path

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailercloud", secret, false)
	if err != nil {
		return nil, err
	}
	record, err := providers.ProviderJSONObject(raw, "Mailercloud response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return record, nil
}
