package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const commonninjaAPIBaseURL = "https://api.commoninja.com/platform/api/v1"

// CommonninjaExecutor implements Common Ninja user, widget, widget type and project actions.
type CommonninjaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCommonninjaExecutor() *CommonninjaExecutor {
	return &CommonninjaExecutor{client: http.DefaultClient, baseURL: commonninjaAPIBaseURL}
}

func (e *CommonninjaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "commonninja.get_user":
		path = "/user"
	case "commonninja.list_widgets":
		path, query = "/widgets", commonninjaQuery(req.Input)
	case "commonninja.list_widget_types":
		path, query = "/widget-types", commonninjaQuery(req.Input)
	case "commonninja.list_projects":
		path, query = "/projects", commonninjaQuery(req.Input)
	case "commonninja.create_widget":
		path, body = "/widgets", req.Input
	case "commonninja.get_widget", "commonninja.get_widget_embed_code", "commonninja.get_widget_editor_url",
		"commonninja.delete_widget", "commonninja.update_widget":
		id, err := commonninjaID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "commonninja.get_widget":
			path = "/widgets/" + providers.JSEncode(id)
		case "commonninja.get_widget_embed_code":
			path = "/widgets/" + providers.JSEncode(id) + "/embed-code"
		case "commonninja.get_widget_editor_url":
			path = "/widgets/" + providers.JSEncode(id) + "/editor"
		case "commonninja.delete_widget":
			path = "/widgets/" + providers.JSEncode(id)
			query = url.Values{}
			if value, ok := req.Input["permanent"].(bool); ok {
				query.Set("permanent", strconv.FormatBool(value))
			}
		case "commonninja.update_widget":
			path = "/widgets/" + providers.JSEncode(id)
			body = map[string]any{}
			for key, value := range req.Input {
				if key != "id" {
					body[key] = value
				}
			}
		}
	case "commonninja.get_widget_type", "commonninja.get_widget_type_schema":
		id, err := commonninjaID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		path = "/widget-types/" + providers.JSEncode(id)
		if req.ActionID == "commonninja.get_widget_type_schema" {
			path += "/schema"
		}
	case "commonninja.get_project":
		id, err := commonninjaID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	method := http.MethodGet
	if body != nil {
		if req.ActionID == "commonninja.update_widget" {
			method = http.MethodPut
		} else {
			method = http.MethodPost
		}
	} else if req.ActionID == "commonninja.delete_widget" {
		method = http.MethodDelete
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Common Ninja", providers.APIKeyHeader("CN-API-Token", ""))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Common Ninja", providers.JSONAPIRequest{
		Method:  method,
		BaseURL: e.baseURL,
		Path:    path,
		Query:   query,
		Body:    body,
	})
	if err != nil {
		return nil, err
	}
	if method == http.MethodDelete {
		return map[string]any{}, nil
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Common Ninja returned a non-object JSON response.")
	}

	return payload, nil
}

func commonninjaID(value any) (string, error) {
	id, err := providers.ProviderInputString(map[string]any{"id": value}, "id")
	if err != nil {
		return "", err
	}
	if id == "." || id == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "id cannot be a dot path segment.")
	}

	return id, nil
}

func commonninjaQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range input {
		if text := providers.ProviderStringValue(value); text != "" {
			query.Set(key, text)
		}
	}

	return query
}
