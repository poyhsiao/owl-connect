package devtools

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

const codegenAPIBaseURL = "https://api.codegen.com"

type codegenCredential struct {
	APIKey         string `json:"apiKey"`
	OrganizationID string `json:"organizationId"`
}

// CodegenExecutor implements Codegen user, organization, repository and agent run actions.
type CodegenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCodegenExecutor() *CodegenExecutor {
	return &CodegenExecutor{client: http.DefaultClient, baseURL: codegenAPIBaseURL}
}

func (e *CodegenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential codegenCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Codegen Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.OrganizationID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Codegen Connection credential needs an organizationId.")
	}

	orgID := strings.TrimSpace(credential.OrganizationID)
	if inputOrg, ok := req.Input["org_id"]; ok {
		orgID = providers.ProviderStringValue(inputOrg)
	}

	var path, key string
	var query url.Values
	switch req.ActionID {
	case "codegen.get_current_user":
		path, key = "/v1/users/me", "user"
	case "codegen.list_organizations":
		path, key = "/v1/organizations", "organizations"
		query = codegenQuery(req.Input, "skip", "limit")
	case "codegen.list_repositories":
		id, err := codegenPositiveID(orgID, "org_id")
		if err != nil {
			return nil, err
		}
		path, key = "/v1/organizations/"+id+"/repos", "repositories"
		query = codegenQuery(req.Input, "skip", "limit")
	case "codegen.list_users":
		id, err := codegenPositiveID(orgID, "org_id")
		if err != nil {
			return nil, err
		}
		path, key = "/v1/organizations/"+id+"/users", "users"
		query = codegenQuery(req.Input, "skip", "limit")
	case "codegen.list_agent_runs":
		id, err := codegenPositiveID(orgID, "org_id")
		if err != nil {
			return nil, err
		}
		path, key = "/v1/organizations/"+id+"/agent/runs", "agent_runs"
		query = codegenQuery(req.Input, "user_id", "source_type", "skip", "limit")
	case "codegen.get_agent_run":
		id, err := codegenPositiveID(orgID, "org_id")
		if err != nil {
			return nil, err
		}
		runID, err := codegenPositiveID(providers.ProviderStringValue(req.Input["agent_run_id"]), "agent_run_id")
		if err != nil {
			return nil, err
		}
		path, key = "/v1/organizations/"+id+"/agent/run/"+runID, "agent_run"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth := providers.APIKeyAuth{HeaderName: "authorization", HeaderValue: "Bearer " + credential.APIKey}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, credential.APIKey, "Codegen", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		ErrorMessageFields: []string{"message", "detail", "error"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Codegen returned a non-object JSON response.")
	}
	if key == "user" || key == "agent_run" {
		return map[string]any{key: record}, nil
	}
	items, ok := record["items"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Codegen %s response is missing items.", key)
	}
	pagination := map[string]any{}
	for _, field := range []string{"total", "page", "size", "pages"} {
		pagination[field] = record[field]
	}

	return map[string]any{key: items, "pagination": pagination}, nil
}

func codegenQuery(input map[string]any, names ...string) url.Values {
	query := url.Values{}
	for _, name := range names {
		if value := providers.ProviderStringValue(input[name]); value != "" {
			query.Set(name, value)
		}
	}

	return query
}

func codegenPositiveID(value, field string) (string, error) {
	number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || number <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return strconv.FormatInt(number, 10), nil
}
