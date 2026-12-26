package devtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const terraformBaseURL = "https://app.terraform.io/api/v2"

type terraformExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTerraformExecutor() *terraformExecutor {
	return &terraformExecutor{client: http.DefaultClient, baseURL: terraformBaseURL}
}

func (e *terraformExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Terraform",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{
			"accept": "application/vnd.api+json", "content-type": "application/vnd.api+json",
		},
		Message: terraformErrorMessage,
		Validate: func(action string, input map[string]any) error {
			for _, key := range terraformRequiredInput(action) {
				if _, err := providers.ProviderInputString(input, key); err != nil {
					return err
				}
			}
			for _, key := range []string{"pageNumber", "pageSize"} {
				if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
					return err
				} else if ok && value <= 0 {
					return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
				}
			}
			return nil
		},
		ExtraQuery: terraformQuery,
		Transform:  terraformTransform,
		Routes: map[string]providers.RESTRoute{
			"terraform.get_account_details":   {Path: "/account/details"},
			"terraform.list_organizations":    {Path: "/organizations"},
			"terraform.get_organization":      {Path: "/organizations/{organizationName}"},
			"terraform.list_workspaces":       {Path: "/organizations/{organizationName}/workspaces"},
			"terraform.get_workspace_by_id":   {Path: "/workspaces/{workspaceId}"},
			"terraform.get_workspace_by_name": {Path: "/organizations/{organizationName}/workspaces/{workspaceName}"},
			"terraform.list_workspace_runs":   {Path: "/workspaces/{workspaceId}/runs"},
			"terraform.get_run":               {Path: "/runs/{runId}"},
		},
	}
	for id, route := range spec.Routes {
		params := map[string]string{}
		for _, segment := range strings.Split(route.Path, "/") {
			if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
				name := strings.TrimSuffix(strings.TrimPrefix(segment, "{"), "}")
				params[name] = name
			}
		}
		route.PathParams = params
		spec.Routes[id] = route
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func terraformRequiredInput(action string) []string {
	switch action {
	case "terraform.get_organization":
		return []string{"organizationName"}
	case "terraform.list_workspaces":
		return []string{"organizationName"}
	case "terraform.get_workspace_by_id", "terraform.list_workspace_runs":
		return []string{"workspaceId"}
	case "terraform.get_workspace_by_name":
		return []string{"organizationName", "workspaceName"}
	case "terraform.get_run":
		return []string{"runId"}
	default:
		return nil
	}
}

func terraformQuery(action string, input map[string]any) map[string]string {
	query := map[string]string{}
	for src, dst := range map[string]string{"pageNumber": "page[number]", "pageSize": "page[size]"} {
		if value, ok, err := providers.ProviderOptionalInt(input, src); err == nil && ok {
			query[dst] = strconv.Itoa(value)
		}
	}
	if action == "terraform.list_workspace_runs" {
		for src, dst := range map[string]string{
			"operations": "filter[operation]", "statuses": "filter[status]", "sources": "filter[source]",
		} {
			if values, _, err := providers.ProviderOptionalStrings(input, src); err == nil && len(values) > 0 {
				query[dst] = strings.Join(values, ",")
			}
		}
		if group := providers.ProviderOptionalString(input, "statusGroup"); group != "" {
			query["filter[status_group]"] = group
		}
	}
	return query
}

func terraformTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Terraform returned an invalid JSON:API payload.")
	}
	included, err := terraformResources(record["included"])
	if err != nil {
		return nil, err
	}
	switch action {
	case "terraform.get_account_details":
		user, err := terraformResource(record["data"], "user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "terraform.get_organization":
		org, err := terraformResource(record["data"], "organization")
		if err != nil {
			return nil, err
		}
		return map[string]any{"organization": org, "included": included}, nil
	case "terraform.get_workspace_by_id", "terraform.get_workspace_by_name":
		workspace, err := terraformResource(record["data"], "workspace")
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspace": workspace, "included": included}, nil
	case "terraform.get_run":
		run, err := terraformResource(record["data"], "run")
		if err != nil {
			return nil, err
		}
		return map[string]any{"run": run, "included": included}, nil
	case "terraform.list_organizations", "terraform.list_workspaces", "terraform.list_workspace_runs":
		items, err := terraformResources(record["data"])
		if err != nil {
			return nil, err
		}
		out := map[string]any{"links": record["links"], "meta": record["meta"], "included": included}
		switch action {
		case "terraform.list_organizations":
			out["organizations"] = items
		case "terraform.list_workspaces":
			out["workspaces"] = items
		case "terraform.list_workspace_runs":
			out["runs"] = items
		}
		return out, nil
	}
	return record, nil
}

func terraformResource(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok || providers.ProviderOptionalString(record, "id") == "" || providers.ProviderOptionalString(record, "type") == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Terraform returned an invalid %s resource.", label)
	}
	return map[string]any{
		"id":            record["id"],
		"type":          record["type"],
		"attributes":    record["attributes"],
		"relationships": record["relationships"],
		"links":         record["links"],
	}, nil
}

func terraformResources(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		if value == nil {
			return []any{}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Terraform returned an invalid resource list.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		resource, err := terraformResource(item, "included")
		if err != nil {
			return nil, err
		}
		out = append(out, resource)
	}
	return out, nil
}

func terraformErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if errorsList, ok := record["errors"].([]any); ok && len(errorsList) > 0 {
			if entry, ok := errorsList[0].(map[string]any); ok {
				for _, key := range []string{"detail", "title"} {
					if text := providers.ProviderOptionalString(entry, key); text != "" {
						return text
					}
				}
			}
		}
		if text := providers.ProviderOptionalString(record, "message"); text != "" {
			return text
		}
	}
	return providers.ProviderRESTPayloadMessage(payload)
}
