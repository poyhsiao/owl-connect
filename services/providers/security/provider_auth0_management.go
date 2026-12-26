package security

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

const auth0ManagementAPISegment = "api/v2"

// auth0ManagementExecutor implements the Auth0 Management API v2 actions.
type auth0ManagementExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAuth0ManagementExecutor() *auth0ManagementExecutor {
	return &auth0ManagementExecutor{client: http.DefaultClient}
}

type auth0ManagementCredential struct {
	APIKey string `json:"apiKey"`
	Domain string `json:"domain"`
}

func (e *auth0ManagementExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "auth0_management.list_users",
		"auth0_management.search_users_by_email",
		"auth0_management.get_user",
		"auth0_management.list_roles",
		"auth0_management.get_role",
		"auth0_management.list_user_roles",
		"auth0_management.list_user_permissions",
		"auth0_management.list_user_effective_permissions",
		"auth0_management.list_user_effective_roles",
		"auth0_management.assign_roles_to_user",
		"auth0_management.remove_roles_from_user",
		"auth0_management.list_role_permissions",
		"auth0_management.add_permissions_to_role",
		"auth0_management.remove_permissions_from_role",
		"auth0_management.list_role_users":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, token, err := providers.ResolveAPIKeySecret(req.Credentials, "Auth0 Management", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	domain, err := auth0ManagementDomain(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = "https://" + domain + "/" + auth0ManagementAPISegment
	}

	switch req.ActionID {
	case "auth0_management.list_users":
		return e.listUsers(ctx, baseURL, token, req.Input)
	case "auth0_management.search_users_by_email":
		return e.searchUsersByEmail(ctx, baseURL, token, req.Input)
	case "auth0_management.get_user":
		return e.getUser(ctx, baseURL, token, req.Input)
	case "auth0_management.list_roles":
		return e.listRoles(ctx, baseURL, token, req.Input)
	case "auth0_management.get_role":
		return e.getRole(ctx, baseURL, token, req.Input)
	case "auth0_management.list_user_roles":
		return e.listUserSubresource(ctx, baseURL, token, req.Input, "userId", "roles", "roles")
	case "auth0_management.list_user_permissions":
		return e.listUserSubresource(ctx, baseURL, token, req.Input, "userId", "permissions", "permissions")
	case "auth0_management.list_user_effective_permissions":
		return e.listUserSubresource(ctx, baseURL, token, req.Input, "userId", "effective-permissions", "permissions")
	case "auth0_management.list_user_effective_roles":
		return e.listUserSubresource(ctx, baseURL, token, req.Input, "userId", "effective-roles", "roles")
	case "auth0_management.assign_roles_to_user":
		return e.updateUserRoles(ctx, baseURL, token, req.Input, http.MethodPost)
	case "auth0_management.remove_roles_from_user":
		return e.updateUserRoles(ctx, baseURL, token, req.Input, http.MethodDelete)
	case "auth0_management.list_role_permissions":
		return e.listRoleSubresource(ctx, baseURL, token, req.Input)
	case "auth0_management.add_permissions_to_role":
		return e.updateRolePermissions(ctx, baseURL, token, req.Input, http.MethodPost)
	case "auth0_management.remove_permissions_from_role":
		return e.updateRolePermissions(ctx, baseURL, token, req.Input, http.MethodDelete)
	default:
		return e.listRoleUsers(ctx, baseURL, token, req.Input)
	}
}

func (e *auth0ManagementExecutor) listUsers(ctx context.Context, baseURL, token string, input map[string]any) (any, error) {
	query, err := auth0PaginationQuery(input)
	if err != nil {
		return nil, err
	}
	if search := providers.ProviderOptionalString(input, "query"); search != "" {
		query.Set("q", search)
		query.Set("search_engine", "v3")
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/users", query, nil)
	if err != nil {
		return nil, err
	}

	return auth0ListOutput(payload, "users")
}

func (e *auth0ManagementExecutor) searchUsersByEmail(ctx context.Context, baseURL, token string, input map[string]any) (any, error) {
	email, err := providers.ProviderInputString(input, "email")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/users-by-email", url.Values{"email": {email}}, nil)
	if err != nil {
		return nil, err
	}

	return auth0ListOutput(payload, "users")
}

func (e *auth0ManagementExecutor) getUser(ctx context.Context, baseURL, token string, input map[string]any) (any, error) {
	userID, err := providers.ProviderInputString(input, "userId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/users/"+url.PathEscape(userID), nil, nil)
	if err != nil {
		return nil, err
	}
	user, err := auth0Object(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"user": user}, nil
}

func (e *auth0ManagementExecutor) listRoles(ctx context.Context, baseURL, token string, input map[string]any) (any, error) {
	query, err := auth0PaginationQuery(input)
	if err != nil {
		return nil, err
	}
	if nameFilter := providers.ProviderOptionalString(input, "nameFilter"); nameFilter != "" {
		query.Set("name_filter", nameFilter)
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/roles", query, nil)
	if err != nil {
		return nil, err
	}

	return auth0ListOutput(payload, "roles")
}

func (e *auth0ManagementExecutor) getRole(ctx context.Context, baseURL, token string, input map[string]any) (any, error) {
	roleID, err := providers.ProviderInputString(input, "roleId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/roles/"+url.PathEscape(roleID), nil, nil)
	if err != nil {
		return nil, err
	}
	role, err := auth0Object(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"role": role}, nil
}

func (e *auth0ManagementExecutor) listUserSubresource(ctx context.Context, baseURL, token string, input map[string]any, idField, path, wrapper string) (any, error) {
	id, err := providers.ProviderInputString(input, idField)
	if err != nil {
		return nil, err
	}
	query, err := auth0PaginationQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/users/"+url.PathEscape(id)+"/"+path, query, nil)
	if err != nil {
		return nil, err
	}

	return auth0ListOutput(payload, wrapper)
}

func (e *auth0ManagementExecutor) updateUserRoles(ctx context.Context, baseURL, token string, input map[string]any, method string) (any, error) {
	userID, err := providers.ProviderInputString(input, "userId")
	if err != nil {
		return nil, err
	}
	roleIDs, err := auth0StringArray(input["roleIds"], "roleIds")
	if err != nil {
		return nil, err
	}
	if _, err := e.request(ctx, baseURL, token, method, "/users/"+url.PathEscape(userID)+"/roles", nil, map[string]any{"roles": roleIDs}); err != nil {
		return nil, err
	}

	return map[string]any{"success": true}, nil
}

func (e *auth0ManagementExecutor) listRoleSubresource(ctx context.Context, baseURL, token string, input map[string]any) (any, error) {
	roleID, err := providers.ProviderInputString(input, "roleId")
	if err != nil {
		return nil, err
	}
	query, err := auth0PaginationQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/roles/"+url.PathEscape(roleID)+"/permissions", query, nil)
	if err != nil {
		return nil, err
	}

	return auth0ListOutput(payload, "permissions")
}

func (e *auth0ManagementExecutor) updateRolePermissions(ctx context.Context, baseURL, token string, input map[string]any, method string) (any, error) {
	roleID, err := providers.ProviderInputString(input, "roleId")
	if err != nil {
		return nil, err
	}
	permissions, err := auth0PermissionInputList(input["permissions"])
	if err != nil {
		return nil, err
	}
	if _, err := e.request(ctx, baseURL, token, method, "/roles/"+url.PathEscape(roleID)+"/permissions", nil, map[string]any{"permissions": permissions}); err != nil {
		return nil, err
	}

	return map[string]any{"success": true}, nil
}

func (e *auth0ManagementExecutor) listRoleUsers(ctx context.Context, baseURL, token string, input map[string]any) (any, error) {
	roleID, err := providers.ProviderInputString(input, "roleId")
	if err != nil {
		return nil, err
	}
	query, err := auth0RoleUsersQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, token, http.MethodGet, "/roles/"+url.PathEscape(roleID)+"/users", query, nil)
	if err != nil {
		return nil, err
	}

	return auth0ListOutput(payload, "users")
}

func (e *auth0ManagementExecutor) request(ctx context.Context, baseURL, token, method, path string, query url.Values, body map[string]any) (any, error) {
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + strings.TrimSpace(token)},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, token)
	}
	if status < 200 || status >= 300 {
		message := auth0ErrorMessage(raw, status)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, token))
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Auth0 Management returned invalid JSON")
	}

	return payload, nil
}

func auth0ErrorMessage(raw []byte, status int) string {
	var payload map[string]any
	if json.Unmarshal(raw, &payload) == nil {
		for _, key := range []string{"message", "error_description", "error"} {
			if text, ok := payload[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return "Auth0 Management request failed with " + strconv.Itoa(status)
}

func auth0Domain(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	if parsed.Scheme != "https" || (parsed.Path != "/" && parsed.Path != "") {
		return ""
	}
	domain := strings.ToLower(parsed.Hostname())
	if len(domain) == 0 || len(domain) > 253 || (!strings.HasSuffix(domain, ".auth0.com") && !strings.HasSuffix(domain, ".auth0app.com")) {
		return ""
	}

	return domain
}

func auth0ManagementDomain(credentials string) (string, error) {
	var credential auth0ManagementCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Auth0 Management Connection credential must be JSON with an apiKey and domain.")
	}
	if strings.TrimSpace(credential.Domain) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Configure auth0_management domain credentials first.")
	}
	domain := auth0Domain(credential.Domain)
	if domain == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "domain must be an Auth0 tenant domain")
	}

	return domain, nil
}

func auth0PaginationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	page, ok, err := providers.ProviderOptionalInt(input, "page")
	if err != nil {
		return nil, err
	}
	if ok {
		query.Set("page", strconv.Itoa(page))
	}
	perPage, ok, err := providers.ProviderOptionalInt(input, "perPage")
	if err != nil {
		return nil, err
	}
	if ok {
		query.Set("per_page", strconv.Itoa(perPage))
	}
	if includeTotals, ok := input["includeTotals"].(bool); ok {
		query.Set("include_totals", strconv.FormatBool(includeTotals))
	}

	return query, nil
}

func auth0RoleUsersQuery(input map[string]any) (url.Values, error) {
	from := providers.ProviderOptionalString(input, "from")
	take, hasTake, err := providers.ProviderOptionalInt(input, "take")
	if err != nil {
		return nil, err
	}
	_, hasPage := input["page"]
	_, hasPerPage := input["perPage"]
	_, hasIncludeTotals := input["includeTotals"]
	usesCheckpoint := from != "" || hasTake
	usesOffset := hasPage || hasPerPage || hasIncludeTotals
	if usesCheckpoint && usesOffset {
		return nil, contract.Errorf(contract.ErrInvalidInput, "list_role_users pagination must use either offset parameters or checkpoint parameters")
	}
	if !usesCheckpoint {
		return auth0PaginationQuery(input)
	}
	query := url.Values{}
	if from != "" {
		query.Set("from", from)
	}
	if hasTake {
		query.Set("take", strconv.Itoa(take))
	}

	return query, nil
}

func auth0StringArray(value any, name string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	result := make([]string, 0, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be a non-empty string.", name, index)
		}
		result = append(result, text)
	}

	return result, nil
}

func auth0PermissionInputList(value any) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "permissions must be an array.")
	}
	result := make([]map[string]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "permissions[%d] must be an object.", index)
		}
		name, err := providers.ProviderInputString(record, "permissionName")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "permissions[%d].permissionName must be a non-empty string.", index)
		}
		resource, err := providers.ProviderInputString(record, "resourceServerIdentifier")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "permissions[%d].resourceServerIdentifier must be a non-empty string.", index)
		}
		result = append(result, map[string]any{
			"permission_name":            name,
			"resource_server_identifier": resource,
		})
	}

	return result, nil
}

func auth0ListOutput(payload any, wrapper string) (map[string]any, error) {
	items, err := auth0ListPayload(payload, wrapper)
	if err != nil {
		return nil, err
	}
	raw, err := auth0RawListPayload(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{wrapper: items, "raw": raw}, nil
}

func auth0ListPayload(payload any, wrapper string) ([]map[string]any, error) {
	if items, ok := payload.([]any); ok {
		return auth0ObjectList(items)
	}
	if record, ok := payload.(map[string]any); ok {
		if items, ok := record[wrapper].([]any); ok {
			return auth0ObjectList(items)
		}
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Auth0 Management %s response was not a list", wrapper)
}

func auth0ObjectList(items []any) ([]map[string]any, error) {
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, err := auth0Object(item)
		if err != nil {
			return nil, err
		}
		result = append(result, record)
	}

	return result, nil
}

func auth0RawListPayload(payload any) (any, error) {
	if items, ok := payload.([]any); ok {
		return auth0ObjectList(items)
	}

	return auth0Object(payload)
}

func auth0Object(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Auth0 Management response was not an object")
	}

	return record, nil
}
