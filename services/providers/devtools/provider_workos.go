package devtools

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const workosAPIBaseURL = "https://api.workos.com"

type workosExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWorkosExecutor() *workosExecutor {
	return &workosExecutor{client: http.DefaultClient, baseURL: workosAPIBaseURL}
}

var workosUserBody = []string{
	"email", "first_name", "last_name", "name", "email_verified", "metadata", "external_id", "password",
}
var workosOrganizationBody = []string{
	"name", "allow_profiles_outside_organization", "domain_data", "metadata", "external_id",
}
var workosMembershipBody = []string{"user_id", "organization_id", "role_slug", "role_slugs"}
var workosListQuery = []string{"before", "after", "limit", "order"}

var workosRoutes = map[string]providers.RESTRoute{
	"workos.list_users": {
		Method: http.MethodGet, Path: "/user_management/users",
		Query: append(append([]string{}, workosListQuery...), "organization_id", "email"),
	},
	"workos.get_user": {
		Method: http.MethodGet, Path: "/user_management/users/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
	"workos.create_user": {
		Method: http.MethodPost, Path: "/user_management/users",
		Required: []string{"email"}, Body: workosUserBody,
	},
	"workos.update_user": {
		Method: http.MethodPut, Path: "/user_management/users/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"}, Body: workosUserBody,
	},
	"workos.list_organizations": {
		Method: http.MethodGet, Path: "/organizations",
		Query: append(append([]string{}, workosListQuery...), "domains", "search"),
	},
	"workos.get_organization": {
		Method: http.MethodGet, Path: "/organizations/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
	"workos.create_organization": {
		Method: http.MethodPost, Path: "/organizations",
		Required: []string{"name"}, Body: workosOrganizationBody,
	},
	"workos.update_organization": {
		Method: http.MethodPut, Path: "/organizations/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"}, Body: workosOrganizationBody,
	},
	"workos.list_organization_memberships": {
		Method: http.MethodGet, Path: "/user_management/organization_memberships",
		Query: append(append([]string{}, workosListQuery...), "organization_id", "user_id", "statuses"),
	},
	"workos.get_organization_membership": {
		Method: http.MethodGet, Path: "/user_management/organization_memberships/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
	"workos.create_organization_membership": {
		Method: http.MethodPost, Path: "/user_management/organization_memberships",
		Required: []string{"user_id", "organization_id"}, Body: workosMembershipBody,
	},
	"workos.update_organization_membership": {
		Method: http.MethodPut, Path: "/user_management/organization_memberships/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"}, Body: workosMembershipBody,
	},
	"workos.deactivate_organization_membership": {
		Method: http.MethodPut, Path: "/user_management/organization_memberships/{id}/deactivate",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
	"workos.reactivate_organization_membership": {
		Method: http.MethodPut, Path: "/user_management/organization_memberships/{id}/reactivate",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
}

func (e *workosExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "WorkOS",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes:  workosRoutes,
		Message: func(payload any, _ int) string {
			return providers.ProviderErrorMessage(payload)
		},
		Transform: workosTransform,
	}, req)
}

func workosTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WorkOS returned an invalid payload.")
	}
	switch action {
	case "workos.list_users":
		return workosListTransform(object, "users"), nil
	case "workos.list_organizations":
		return workosListTransform(object, "organizations"), nil
	case "workos.list_organization_memberships":
		return workosListTransform(object, "organization_memberships"), nil
	case "workos.get_user", "workos.create_user", "workos.update_user":
		return workosObjectTransform(object, "user"), nil
	case "workos.get_organization", "workos.create_organization", "workos.update_organization":
		return workosObjectTransform(object, "organization"), nil
	default:
		return workosObjectTransform(object, "organization_membership"), nil
	}
}

func workosListTransform(object map[string]any, key string) map[string]any {
	items, _ := object["data"].([]any)
	return map[string]any{
		key:             items,
		"list_metadata": providers.ProviderNullableObject(object["list_metadata"]),
		"raw":           object,
	}
}

func workosObjectTransform(object map[string]any, key string) map[string]any {
	record, ok := object[key].(map[string]any)
	if !ok {
		record = object
	}
	return map[string]any{key: record, "raw": object}
}
