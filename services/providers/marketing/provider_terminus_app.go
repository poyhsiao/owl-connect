package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// terminusAppBaseURL is the Terminus App API root.
const terminusAppBaseURL = "https://api.terminusapp.com"

// TerminusAppExecutor implements the Terminus App project, convention and link actions.
type TerminusAppExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewTerminusAppExecutor() *TerminusAppExecutor {
	return &TerminusAppExecutor{Client: http.DefaultClient, BaseURL: terminusAppBaseURL}
}

func (e *TerminusAppExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return terminusAppBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *TerminusAppExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *TerminusAppExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "terminus_app.list_projects",
		"terminus_app.list_conventions",
		"terminus_app.get_convention",
		"terminus_app.list_links",
		"terminus_app.create_link":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Terminus App", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := "/v1/projects/"
	query := url.Values{}
	var body any
	var projectID string
	if req.ActionID != "terminus_app.list_projects" {
		projectID, err = providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
	}
	switch req.ActionID {
	case "terminus_app.list_projects":
		if err := terminusPagination(query, req.Input); err != nil {
			return nil, err
		}
	case "terminus_app.list_conventions":
		path = "/v1/projects/" + url.PathEscape(projectID) + "/conventions"
		if err := terminusPagination(query, req.Input); err != nil {
			return nil, err
		}
	case "terminus_app.get_convention":
		conventionID, ok, err := providers.ProviderOptionalInt(req.Input, "conventionId")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "conventionId must be an integer.")
		}
		path = "/v1/projects/" + url.PathEscape(projectID) + "/conventions/" + strconv.Itoa(conventionID)
	case "terminus_app.list_links":
		path = "/v1/projects/" + url.PathEscape(projectID) + "/links"
		if err := terminusPagination(query, req.Input); err != nil {
			return nil, err
		}
		if createdAfter, ok, err := providers.ProviderOptionalInt(req.Input, "createdAfter"); err != nil {
			return nil, err
		} else if ok {
			query.Set("created_at[gt]", strconv.Itoa(createdAfter))
		}
		if updatedAfter, ok, err := providers.ProviderOptionalInt(req.Input, "updatedAfter"); err != nil {
			return nil, err
		} else if ok {
			query.Set("updated_at[gt]", strconv.Itoa(updatedAfter))
		}
	case "terminus_app.create_link":
		path = "/v1/projects/" + url.PathEscape(projectID) + "/links"
		method = http.MethodPost
		body, err = terminusCreateLinkBody(req.Input)
		if err != nil {
			return nil, err
		}
	}

	requestURL := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method,
		URL:    requestURL,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, terminusErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONObject(raw, "Terminus App")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "terminus_app.list_projects":
		return terminusList(payload, "projects")
	case "terminus_app.list_conventions":
		return terminusList(payload, "conventions")
	case "terminus_app.list_links":
		return terminusList(payload, "links")
	case "terminus_app.get_convention":
		return map[string]any{"convention": payload}, nil
	default:
		return map[string]any{"link": payload}, nil
	}
}

func terminusPagination(query url.Values, input map[string]any) error {
	for _, field := range []string{"page", "items"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return err
		}
		if ok {
			query.Set(field, strconv.Itoa(value))
		}
	}

	return nil
}

func terminusList(payload map[string]any, name string) (map[string]any, error) {
	data, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Terminus list response data must be an array.")
	}
	meta, ok := payload["meta"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Terminus list response meta must be an object.")
	}

	return map[string]any{name: data, "meta": meta}, nil
}

func terminusCreateLinkBody(input map[string]any) (map[string]any, error) {
	linkURL, err := providers.ProviderInputString(input, "url")
	if err != nil {
		return nil, err
	}

	body := map[string]any{"url": linkURL}
	if convention, ok := input["convention"].(map[string]any); ok {
		fields := make([]any, 0)
		if list, ok := convention["inputFields"].([]any); ok {
			for _, item := range list {
				field, ok := item.(map[string]any)
				if !ok {
					continue
				}
				entry := map[string]any{}
				if id, ok, err := providers.ProviderOptionalInt(field, "fieldId"); err != nil {
					return nil, err
				} else if ok {
					entry["field_id"] = id
				}
				if value := providers.ProviderOptionalString(field, "inputValue"); value != "" {
					entry["input_value"] = value
				}
				fields = append(fields, entry)
			}
		}
		conventionBody := map[string]any{"input_fields": fields}
		if id, ok, err := providers.ProviderOptionalInt(convention, "id"); err != nil {
			return nil, err
		} else if ok {
			conventionBody["id"] = id
		}
		body["convention"] = conventionBody
	}
	if utm, ok := input["utm"].(map[string]any); ok {
		mapped := map[string]any{}
		for _, field := range []string{"campaign", "medium", "source", "content", "term"} {
			if value, ok := utm[field]; ok && value != nil {
				mapped[field] = value
			}
		}
		body["utm"] = mapped
	}
	for _, field := range []struct {
		input string
		body  string
	}{
		{"custom", "custom"},
		{"info", "info"},
		{"labelNames", "label_names"},
	} {
		if value, ok := input[field.input]; ok && value != nil {
			body[field.body] = value
		}
	}
	if description := providers.ProviderOptionalString(input, "description"); description != "" {
		body["description"] = description
	}
	if shortURLKey := providers.ProviderOptionalString(input, "shortUrlKey"); shortURLKey != "" {
		body["short_url_key"] = shortURLKey
	}
	if value, ok := input["skipMonitoring"].(bool); ok {
		body["skip_monitoring"] = value
	}
	if value, ok := input["skipUrlValidation"].(bool); ok {
		body["skip_url_validation"] = value
	}

	return body, nil
}

func terminusErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
