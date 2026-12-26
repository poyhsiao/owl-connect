package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const postgridAPIBaseURL = "https://api.postgrid.com/print-mail/v1"

type postgridExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPostgridExecutor() *postgridExecutor {
	return &postgridExecutor{client: http.DefaultClient, baseURL: postgridAPIBaseURL}
}

func (e *postgridExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PostGrid", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "postgrid.create_contact":
		line1, err := providers.ProviderInputString(req.Input, "addressLine1")
		if err != nil {
			return nil, err
		}
		country, err := providers.ProviderInputString(req.Input, "countryCode")
		if err != nil {
			return nil, err
		}
		fields := providers.ProviderPickMap(req.Input, "addressLine2", "city", "provinceOrState", "postalOrZip", "companyName", "firstName", "lastName", "email", "phoneNumber", "jobTitle", "description", "metadata")
		fields["addressLine1"] = line1
		fields["countryCode"] = strings.ToUpper(country)
		for _, key := range []string{"skipVerification", "forceVerifiedStatus"} {
			if value, ok, err := providers.OptionalBool(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				fields[key] = value
			}
		}
		method, path, body = http.MethodPost, "/contacts", fields
	case "postgrid.list_contacts", "postgrid.list_templates":
		method, path = http.MethodGet, map[bool]string{true: "/contacts", false: "/templates"}[req.ActionID == "postgrid.list_contacts"]
		query, err = postgridListParams(req.Input)
		if err != nil {
			return nil, err
		}
	case "postgrid.get_contact", "postgrid.delete_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = postgridResourceMethod(req.ActionID), "/contacts/"+providers.JSEncode(id)
	case "postgrid.create_template":
		method, path, body = http.MethodPost, "/templates", providers.ProviderPickMap(req.Input, "html", "description", "metadata")
	case "postgrid.get_template", "postgrid.delete_template", "postgrid.update_template":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = postgridResourceMethod(req.ActionID), "/templates/"+providers.JSEncode(id)
		if req.ActionID == "postgrid.update_template" {
			body = providers.ProviderPickMap(req.Input, "html", "description", "metadata")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "user-agent": providers.ProviderUserAgent, "x-api-key": auth.HeaderValue}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers, Body: body}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "PostGrid", secret, false)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "PostGrid returned an invalid payload")
	}
	return value, nil
}

func postgridResourceMethod(action string) string {
	switch action {
	case "postgrid.delete_contact", "postgrid.delete_template":
		return http.MethodDelete
	case "postgrid.update_template":
		return http.MethodPost
	default:
		return http.MethodGet
	}
}

func postgridListParams(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, key := range []string{"skip", "limit"} {
		if value, ok, err := providers.ProviderOptionalNumber(input, key); err != nil {
			return nil, err
		} else if ok {
			query.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	if search := providers.ProviderOptionalString(input, "search"); search != "" {
		query.Set("search", search)
	}
	return query, nil
}
