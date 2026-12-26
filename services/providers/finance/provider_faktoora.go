package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const faktooraBaseURL = "https://api.faktoora.com/api/v1"

type faktooraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFaktooraExecutor() *faktooraExecutor {
	return &faktooraExecutor{client: http.DefaultClient, baseURL: faktooraBaseURL}
}

var faktooraActions = map[string]bool{
	"faktoora.list_projects":           true,
	"faktoora.create_project":          true,
	"faktoora.get_project":             true,
	"faktoora.update_project":          true,
	"faktoora.delete_project":          true,
	"faktoora.attach_project_document": true,
	"faktoora.detach_project_document": true,
}

var faktooraProjectFields = []string{
	"name", "description", "place", "eta", "estMinutes", "currency", "status", "customerId",
}

func (e *faktooraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !faktooraActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Faktoora", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	query := url.Values{}
	path := ""
	var body any

	switch req.ActionID {
	case "faktoora.list_projects":
		path = "/projects"
		for _, field := range []string{"page", "perPage", "sort", "order"} {
			if value := providers.ProviderStringValue(req.Input[field]); value != "" {
				query.Set(field, value)
			}
		}
		if keyword := providers.ProviderOptionalString(req.Input, "keyword"); keyword != "" {
			query.Set("keyword", keyword)
		}
		for _, field := range []string{"status", "customerId"} {
			if items, ok := req.Input[field].([]any); ok {
				for _, item := range items {
					if value := providers.ProviderStringValue(item); value != "" {
						query.Add(field, value)
					}
				}
			}
		}
	case "faktoora.create_project":
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/project"
		body = faktooraProjectBody(req.Input)
	case "faktoora.get_project", "faktoora.update_project", "faktoora.delete_project":
		projectID, err := faktooraRequiredString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/project/" + providers.JSEncode(projectID)
		if req.ActionID == "faktoora.update_project" {
			method, body = http.MethodPatch, faktooraProjectBody(req.Input)
		} else if req.ActionID == "faktoora.delete_project" {
			method = http.MethodDelete
		}
	case "faktoora.attach_project_document", "faktoora.detach_project_document":
		projectID, err := faktooraRequiredString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		documentID, err := faktooraRequiredString(req.Input, "documentId")
		if err != nil {
			return nil, err
		}
		documentType, err := faktooraRequiredString(req.Input, "documentType")
		if err != nil {
			return nil, err
		}
		path = "/project/" + providers.JSEncode(projectID) + "/document"
		if req.ActionID == "faktoora.attach_project_document" {
			method = http.MethodPost
		} else {
			method = http.MethodDelete
		}
		body = map[string]any{"documentId": documentID, "documentType": documentType}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, faktooraErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Faktoora returned invalid JSON."), secret)
	}
	return value, nil
}

func faktooraRequiredString(input map[string]any, field string) (string, error) {
	value, _ := input[field].(string)
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	return value, nil
}

func faktooraProjectBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, field := range faktooraProjectFields {
		if value, present := input[field]; present && value != nil {
			body[field] = value
		}
	}
	return body
}

func faktooraErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
