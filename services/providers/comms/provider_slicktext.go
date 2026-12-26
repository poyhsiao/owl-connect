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

const slicktextAPIBaseURL = "https://dev.slicktext.com/v1"

type slicktextExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSlicktextExecutor() *slicktextExecutor {
	return &slicktextExecutor{client: http.DefaultClient, baseURL: slicktextAPIBaseURL}
}

var slicktextContactFields = []string{
	"mobile_number", "first_name", "last_name", "email", "birthdate", "address", "city", "state",
	"zip", "country", "timezone", "language", "opt_in_status", "custom_fields",
}

func (e *slicktextExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "SlickText")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{
		"accept":        "application/json",
		"Authorization": "Bearer " + secret,
		"user-agent":    providers.ProviderUserAgent,
	}
	base := strings.TrimRight(e.baseURL, "/")

	var method, path string
	var body map[string]any
	var query url.Values

	switch req.ActionID {
	case "slicktext.get_brand":
		method, path = http.MethodGet, "/brands"
	case "slicktext.list_contacts":
		brandID, err := slicktextBrandID(ctx, e, secret)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/brands/"+brandID+"/contacts"
		query = url.Values{}
		for _, key := range []string{"limit", "offset", "page", "pageSize"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok && value >= 0 {
				query.Set(key, strconv.Itoa(value))
			}
		}
	case "slicktext.create_contact":
		brandID, err := slicktextBrandID(ctx, e, secret)
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/brands/"+brandID+"/contacts", providers.ProviderPickMap(input, slicktextContactFields...)
	case "slicktext.get_contact", "slicktext.update_contact", "slicktext.delete_contact":
		brandID, err := slicktextBrandID(ctx, e, secret)
		if err != nil {
			return nil, err
		}
		contactID, err := providers.ProviderInputString(input, "contact_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/brands/"+brandID+"/contacts/"+providers.JSEncode(strings.TrimSpace(contactID))
		if req.ActionID == "slicktext.update_contact" {
			method, body = http.MethodPut, providers.ProviderPickMap(input, slicktextContactFields...)
		} else if req.ActionID == "slicktext.delete_contact" {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "SlickText")
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if value == nil {
		return map[string]any{}, nil
	}
	return value, nil
}

func slicktextBrandID(ctx context.Context, e *slicktextExecutor, secret string) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: strings.TrimRight(e.baseURL, "/") + "/brands",
		Headers: map[string]string{"accept": "application/json", "Authorization": "Bearer " + secret, "user-agent": providers.ProviderUserAgent},
	})
	if err != nil {
		return "", providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return "", providers.ProviderUpstreamError(raw, status, secret, "SlickText")
	}
	brand, err := providers.ProviderJSONObject(raw, "SlickText")
	if err != nil {
		return "", providers.ProviderRedactError(err, secret)
	}
	id, ok := providers.ProviderInteger(brand["brand_id"])
	if !ok || id <= 0 {
		return "", contract.Errorf(contract.ErrProviderRequest, "SlickText brand_id was invalid.")
	}
	return strconv.Itoa(id), nil
}
