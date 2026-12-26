package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const simpletextingAPIBaseURL = "https://api-app2.simpletexting.com/v2"

type simpletextingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSimpletextingExecutor() *simpletextingExecutor {
	return &simpletextingExecutor{client: http.DefaultClient, baseURL: simpletextingAPIBaseURL}
}

func (e *simpletextingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "SimpleTexting")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method, endpoint := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	emptySuccess := false

	switch req.ActionID {
	case "simpletexting.get_account":
		endpoint = "/api/tenant"
	case "simpletexting.list_contacts", "simpletexting.list_contact_lists", "simpletexting.list_segments", "simpletexting.list_custom_fields":
		endpoints := map[string]string{
			"simpletexting.list_contacts":      "/api/contacts",
			"simpletexting.list_contact_lists": "/api/contact-lists",
			"simpletexting.list_segments":      "/api/contact-segments",
			"simpletexting.list_custom_fields": "/api/custom-fields",
		}
		endpoint = endpoints[req.ActionID]
		for key, value := range input {
			if value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	case "simpletexting.get_contact", "simpletexting.delete_contact":
		segment, err := simpletextingSegment(input, "contactIdOrNumber")
		if err != nil {
			return nil, err
		}
		endpoint = "/api/contacts/" + segment
		if req.ActionID == "simpletexting.delete_contact" {
			method, emptySuccess = http.MethodDelete, true
		}
	case "simpletexting.create_contact", "simpletexting.update_contact":
		body = providers.ProviderPickMap(input, "contactPhone", "firstName", "lastName", "email", "birthday", "customFields", "comment", "listIds")
		if req.ActionID == "simpletexting.create_contact" {
			method, endpoint = http.MethodPost, "/api/contacts"
		} else {
			segment, err := simpletextingSegment(input, "contactIdOrNumber")
			if err != nil {
				return nil, err
			}
			method, endpoint = http.MethodPut, "/api/contacts/"+segment
		}
		for _, key := range []string{"upsert", "listsReplacement"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	case "simpletexting.get_contact_list", "simpletexting.delete_contact_list", "simpletexting.create_contact_list", "simpletexting.update_contact_list":
		switch req.ActionID {
		case "simpletexting.create_contact_list":
			method, endpoint = http.MethodPost, "/api/contact-lists"
		case "simpletexting.update_contact_list":
			method = http.MethodPut
			segment, err := simpletextingSegment(input, "listIdOrName")
			if err != nil {
				return nil, err
			}
			endpoint = "/api/contact-lists/" + segment
		default:
			segment, err := simpletextingSegment(input, "listIdOrName")
			if err != nil {
				return nil, err
			}
			endpoint = "/api/contact-lists/" + segment
			if req.ActionID == "simpletexting.delete_contact_list" {
				method, emptySuccess = http.MethodDelete, true
			}
		}
		if req.ActionID == "simpletexting.create_contact_list" || req.ActionID == "simpletexting.update_contact_list" {
			body = providers.ProviderPickMap(input, "name")
		}
	case "simpletexting.add_contact_to_list":
		segment, err := simpletextingSegment(input, "listIdOrName")
		if err != nil {
			return nil, err
		}
		method, endpoint, emptySuccess = http.MethodPost, "/api/contact-lists/"+segment+"/contacts", true
		body = providers.ProviderPickMap(input, "contactPhoneOrId")
	case "simpletexting.remove_contact_from_list":
		list, err := simpletextingSegment(input, "listIdOrName")
		if err != nil {
			return nil, err
		}
		contact, err := simpletextingSegment(input, "contactPhoneOrId")
		if err != nil {
			return nil, err
		}
		method, endpoint, emptySuccess = http.MethodDelete, "/api/contact-lists/"+list+"/contacts/"+contact, true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + endpoint
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":        "application/json",
		"Authorization": "Bearer " + secret,
		"user-agent":    providers.ProviderUserAgent,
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
		return nil, providers.ProviderUpstreamError(raw, status, secret, "SimpleTexting")
	}
	if emptySuccess && strings.TrimSpace(string(raw)) == "" {
		return map[string]any{"success": true}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "SimpleTexting")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return payload, nil
}

func simpletextingSegment(input map[string]any, key string) (string, error) {
	value, err := providers.ProviderInputString(input, key)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not be a dot path segment.", key)
	}
	return providers.JSEncode(value), nil
}
