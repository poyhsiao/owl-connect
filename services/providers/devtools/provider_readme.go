package devtools

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const readmeAPIBaseURL = "https://dash.readme.com/api/v1"

type readmeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewReadmeExecutor() *readmeExecutor {
	return &readmeExecutor{client: http.DefaultClient, baseURL: readmeAPIBaseURL}
}

type readmeRoute struct {
	method        string
	path          string
	suffix        string
	pathParam     string
	query         []string
	versionHeader bool
	singleKey     string
	listKey       string
	raw           bool
	pagination    bool
	deleted       bool
	ask           bool
	production    bool
}

var readmeRoutes = map[string]readmeRoute{
	"readme.get_project":              {path: "/", singleKey: "project"},
	"readme.list_versions":            {path: "/version", listKey: "versions", raw: true},
	"readme.get_version":              {path: "/version/", pathParam: "versionId", singleKey: "version"},
	"readme.create_version":           {method: http.MethodPost, path: "/version", singleKey: "version"},
	"readme.update_version":           {method: http.MethodPut, path: "/version/", pathParam: "versionId", singleKey: "version"},
	"readme.delete_version":           {method: http.MethodDelete, path: "/version/", pathParam: "versionId", deleted: true},
	"readme.list_categories":          {path: "/categories", query: []string{"perPage", "page"}, versionHeader: true, listKey: "categories", pagination: true},
	"readme.create_category":          {method: http.MethodPost, path: "/categories", versionHeader: true, singleKey: "category"},
	"readme.get_category":             {path: "/categories/", pathParam: "slug", versionHeader: true, singleKey: "category"},
	"readme.update_category":          {method: http.MethodPut, path: "/categories/", pathParam: "slug", versionHeader: true, singleKey: "category"},
	"readme.delete_category":          {method: http.MethodDelete, path: "/categories/", pathParam: "slug", versionHeader: true, deleted: true},
	"readme.list_category_docs":       {path: "/categories/", pathParam: "slug", suffix: "/docs", versionHeader: true, listKey: "docs", raw: true},
	"readme.search_docs":              {method: http.MethodPost, path: "/docs/search", query: []string{"search"}, versionHeader: true, listKey: "results", raw: true},
	"readme.create_doc":               {method: http.MethodPost, path: "/docs", versionHeader: true, singleKey: "doc"},
	"readme.get_doc":                  {path: "/docs/", pathParam: "slug", versionHeader: true, production: true, singleKey: "doc"},
	"readme.update_doc":               {method: http.MethodPut, path: "/docs/", pathParam: "slug", versionHeader: true, singleKey: "doc"},
	"readme.delete_doc":               {method: http.MethodDelete, path: "/docs/", pathParam: "slug", versionHeader: true, deleted: true},
	"readme.list_custom_pages":        {path: "/custompages", query: []string{"perPage", "page"}, listKey: "customPages", pagination: true},
	"readme.create_custom_page":       {method: http.MethodPost, path: "/custompages", singleKey: "customPage"},
	"readme.get_custom_page":          {path: "/custompages/", pathParam: "slug", singleKey: "customPage"},
	"readme.update_custom_page":       {method: http.MethodPut, path: "/custompages/", pathParam: "slug", singleKey: "customPage"},
	"readme.delete_custom_page":       {method: http.MethodDelete, path: "/custompages/", pathParam: "slug", deleted: true},
	"readme.list_changelogs":          {path: "/changelogs", query: []string{"perPage", "page"}, listKey: "changelogs", pagination: true},
	"readme.create_changelog":         {method: http.MethodPost, path: "/changelogs", singleKey: "changelog"},
	"readme.get_changelog":            {path: "/changelogs/", pathParam: "slug", singleKey: "changelog"},
	"readme.update_changelog":         {method: http.MethodPut, path: "/changelogs/", pathParam: "slug", singleKey: "changelog"},
	"readme.delete_changelog":         {method: http.MethodDelete, path: "/changelogs/", pathParam: "slug", deleted: true},
	"readme.list_api_specifications":  {path: "/api-specification", query: []string{"perPage", "page"}, versionHeader: true, listKey: "apiSpecifications", raw: true, pagination: true},
	"readme.delete_api_specification": {method: http.MethodDelete, path: "/api-specification/", pathParam: "id", deleted: true},
	"readme.get_api_registry":         {path: "/api-registry/", pathParam: "uuid", singleKey: "registry"},
	"readme.get_openapi_schema":       {path: "/schema", singleKey: "schema"},
	"readme.list_outbound_ips":        {path: "/outbound-ips", listKey: "outboundIps"},
	"readme.ask_owlbot":               {method: http.MethodPost, path: "/owlbot/ask", ask: true},
}

func (e *readmeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := readmeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "ReadMe")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathParam != "" {
		value, err := providers.ProviderInputString(input, route.pathParam)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(strings.TrimSpace(value))
	}
	if route.production && input["production"] == true {
		path += "/production"
	}
	path += route.suffix
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(secret+":")),
	}
	if route.versionHeader {
		if version := strings.TrimSpace(providers.ProviderOptionalString(input, "version")); version != "" {
			headers["x-readme-version"] = version
		}
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers, ResponseHeader: &http.Header{}}
	if method == http.MethodPost || method == http.MethodPut {
		var body map[string]any
		if route.ask {
			question, err := providers.ProviderInputString(input, "question")
			if err != nil {
				return nil, err
			}
			body = map[string]any{"question": question, "stream": false}
		} else if route.query == nil {
			omit := map[string]bool{"perPage": true, "page": true, "production": true}
			if route.versionHeader {
				omit["version"] = true
			}
			if route.pathParam != "" {
				omit[route.pathParam] = true
			}
			body = map[string]any{}
			for key, value := range input {
				if !omit[key] {
					body[key] = value
				}
			}
		}
		if body != nil {
			call.Body = body
			call.Headers["content-type"] = "application/json"
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(readmeStatusError(status, raw, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if route.deleted {
		return map[string]any{"deleted": true}, nil
	}
	if route.ask {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReadMe returned an invalid ask response.")
		}
		result := map[string]any{"raw": record}
		if answer, ok := record["answer"].(string); ok {
			result["answer"] = answer
		}
		if sources, ok := record["sources"].([]any); ok {
			result["sources"] = sources
		}
		return result, nil
	}
	if route.listKey != "" {
		items, ok := payload.([]any)
		if !ok {
			if record, isObject := payload.(map[string]any); isObject {
				items, ok = record["data"].([]any)
			}
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ReadMe returned an unexpected list response.")
		}
		result := map[string]any{route.listKey: items}
		if route.raw {
			result["raw"] = payload
		}
		if route.pagination {
			if link := call.ResponseHeader.Get("link"); link != "" {
				result["link"] = link
			}
			if total, err := strconv.Atoi(strings.TrimSpace(call.ResponseHeader.Get("x-total-count"))); err == nil {
				result["totalCount"] = total
			}
		}
		return result, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ReadMe returned an invalid payload.")
	}

	return map[string]any{route.singleKey: object}, nil
}

func readmeStatusError(status int, raw []byte, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
	}
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = "ReadMe request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
