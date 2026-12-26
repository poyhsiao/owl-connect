package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const surecontactAPIBaseURL = "https://api.surecontact.com/api/v1/public"

type surecontactExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSurecontactExecutor() *surecontactExecutor {
	return &surecontactExecutor{client: http.DefaultClient, baseURL: surecontactAPIBaseURL}
}

type surecontactRoute struct {
	method   string
	path     string
	kind     string // "list", "get", "create", "mutation"
	output   string
	idField  string
	query    []string
	bodyKeys []string
	bodyName string
	idName   string
}

var surecontactContactListQuery = []string{"page", "perPage", "search", "status", "listUuid", "tagUuid"}
var surecontactListQuery = []string{"page", "perPage", "search"}

var surecontactRoutes = map[string]surecontactRoute{
	"surecontact.list_contacts":             {method: http.MethodGet, path: "/contacts", kind: "list", output: "contacts", query: surecontactContactListQuery},
	"surecontact.get_contact":               {method: http.MethodGet, path: "/contacts/%s", kind: "get", output: "contact", idField: "uuid"},
	"surecontact.get_contact_by_email":      {method: http.MethodGet, path: "/contacts/email/%s", kind: "get", output: "contact", idField: "email"},
	"surecontact.create_contact":            {method: http.MethodPost, path: "/contacts", kind: "create", output: "contact", bodyKeys: []string{"email", "firstName", "lastName", "phone", "status", "customFields", "listUuids", "tagUuids"}},
	"surecontact.upsert_contact":            {method: http.MethodPost, path: "/contacts/upsert", kind: "create", output: "contact", bodyKeys: []string{"email", "firstName", "lastName", "phone", "status", "customFields", "listUuids", "tagUuids"}},
	"surecontact.update_contact":            {method: http.MethodPut, path: "/contacts/%s", kind: "create", output: "contact", idField: "contactUuid", bodyKeys: []string{"email", "firstName", "lastName", "phone", "status", "customFields", "listUuids", "tagUuids"}},
	"surecontact.delete_contact":            {method: http.MethodDelete, path: "/contacts/%s", kind: "mutation", idField: "uuid"},
	"surecontact.attach_contact_tags":       {method: http.MethodPost, path: "/contacts/%s/tags/attach", kind: "mutation", idField: "contactUuid", bodyName: "tag_uuids", bodyKeys: []string{"uuids"}},
	"surecontact.detach_contact_tags":       {method: http.MethodPost, path: "/contacts/%s/tags/detach", kind: "mutation", idField: "contactUuid", bodyName: "tag_uuids", bodyKeys: []string{"uuids"}},
	"surecontact.attach_contact_lists":      {method: http.MethodPost, path: "/contacts/%s/lists/attach", kind: "mutation", idField: "contactUuid", bodyName: "list_uuids", bodyKeys: []string{"uuids"}},
	"surecontact.detach_contact_lists":      {method: http.MethodPost, path: "/contacts/%s/lists/detach", kind: "mutation", idField: "contactUuid", bodyName: "list_uuids", bodyKeys: []string{"uuids"}},
	"surecontact.list_lists":                {method: http.MethodGet, path: "/lists", kind: "list", output: "lists", query: surecontactListQuery},
	"surecontact.get_list":                  {method: http.MethodGet, path: "/lists/%s", kind: "get", output: "list", idField: "uuid"},
	"surecontact.create_list":               {method: http.MethodPost, path: "/lists", kind: "create", output: "list", bodyKeys: []string{"name", "description"}},
	"surecontact.update_list":               {method: http.MethodPut, path: "/lists/%s", kind: "create", output: "list", idField: "listUuid", bodyKeys: []string{"name", "description"}},
	"surecontact.delete_list":               {method: http.MethodDelete, path: "/lists/%s", kind: "mutation", idField: "uuid"},
	"surecontact.add_contacts_to_list":      {method: http.MethodPost, path: "/lists/%s/contacts/add", kind: "mutation", idField: "listUuid", bodyName: "contact_uuids", bodyKeys: []string{"contactUuids"}},
	"surecontact.remove_contacts_from_list": {method: http.MethodPost, path: "/lists/%s/contacts/remove", kind: "mutation", idField: "listUuid", bodyName: "contact_uuids", bodyKeys: []string{"contactUuids"}},
	"surecontact.list_tags":                 {method: http.MethodGet, path: "/tags", kind: "list", output: "tags", query: surecontactListQuery},
	"surecontact.get_tag":                   {method: http.MethodGet, path: "/tags/%s", kind: "get", output: "tag", idField: "uuid"},
	"surecontact.create_tag":                {method: http.MethodPost, path: "/tags", kind: "create", output: "tag", bodyKeys: []string{"name"}},
	"surecontact.update_tag":                {method: http.MethodPut, path: "/tags/%s", kind: "create", output: "tag", idField: "tagUuid", bodyKeys: []string{"name"}},
	"surecontact.delete_tag":                {method: http.MethodDelete, path: "/tags/%s", kind: "mutation", idField: "uuid"},
}

func (e *surecontactExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SureContact", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	route, ok := surecontactRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.idField != "" {
		id, err := providers.ProviderInputString(input, route.idField)
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "%s", providers.JSEncode(id), 1)
	}
	query := url.Values{}
	for _, key := range route.query {
		if value := input[key]; value != nil && value != "" {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	callURL := e.baseURL + path
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	var body any
	if len(route.bodyKeys) > 0 {
		payload := map[string]any{}
		for _, key := range route.bodyKeys {
			if value, present := input[key]; present {
				payload[surecontactBodyKey(key)] = value
			}
		}
		if route.bodyName != "" {
			body = map[string]any{route.bodyName: payload[surecontactBodyKey(route.bodyKeys[0])]}
		} else {
			body = payload
		}
		headers["content-type"] = "application/json"
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: route.method, URL: callURL, Headers: headers, Body: body,
	}, "SureContact", secret, true)
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValueExact(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if value == nil {
		return map[string]any{}, nil
	}
	payload, ok := value.(map[string]any)
	if !ok {
		return map[string]any{"raw": value}, nil
	}
	switch route.kind {
	case "list":
		keys := []string{route.output, "data"}
		items := []any{}
		for _, key := range keys {
			if list, ok := payload[key].([]any); ok {
				items = list
				break
			}
		}
		candidate := payload
		if meta, ok := payload["meta"].(map[string]any); ok && len(meta) > 0 {
			candidate = meta
		}
		var pagination any
		if _, hasPage := candidate["current_page"]; hasPage {
			pagination = surecontactPick(candidate, "current_page", "per_page", "total", "last_page")
		} else if _, hasTotal := candidate["total"]; hasTotal {
			pagination = surecontactPick(candidate, "current_page", "per_page", "total", "last_page")
		}
		return map[string]any{route.output: items, "pagination": pagination, "raw": payload}, nil
	case "get":
		return map[string]any{route.output: surecontactNestedOrObject(payload, route.output), "raw": payload}, nil
	case "create":
		return map[string]any{route.output: surecontactNestedOrObject(payload, route.output), "raw": payload}, nil
	default:
		success := true
		if flag, ok := payload["success"].(bool); ok {
			success = flag
		}
		return map[string]any{"success": success, "message": providers.ProviderNullableString(payload["message"]), "raw": payload}, nil
	}
}

func surecontactBodyKey(key string) string {
	switch key {
	case "firstName":
		return "first_name"
	case "lastName":
		return "last_name"
	case "customFields":
		return "custom_fields"
	case "listUuids":
		return "list_uuids"
	case "tagUuids":
		return "tag_uuids"
	default:
		return key
	}
}

func surecontactNestedOrObject(payload map[string]any, key string) map[string]any {
	if nested, ok := payload[key].(map[string]any); ok {
		return nested
	}
	return payload
}

func surecontactPick(payload map[string]any, keys ...string) map[string]any {
	result := map[string]any{}
	for _, key := range keys {
		if value, ok := payload[key]; ok {
			result[key] = value
		}
	}
	return result
}
