package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const permitIOBaseURL = "https://api.permit.io"

type permitIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPermitIOExecutor() *permitIOExecutor {
	return &permitIOExecutor{client: http.DefaultClient, baseURL: permitIOBaseURL}
}

type permitIOCredential struct {
	APIKey   string `json:"apiKey"`
	Metadata struct {
		ProjectID     string `json:"projectId"`
		EnvironmentID string `json:"environmentId"`
	} `json:"metadata"`
}

type permitIORoute struct {
	method       string
	suffix       string
	pathKey      string
	queryFields  []string
	bodyFields   []string
	required     []string
	emptySuccess bool
}

var permitIORoutes = map[string]permitIORoute{
	"permit_io.list_users": {
		suffix: "/users", queryFields: []string{"search", "role"},
	},
	"permit_io.get_user":      {suffix: "/users/", pathKey: "userId", required: []string{"userId"}},
	"permit_io.create_user":   {method: http.MethodPost, suffix: "/users", bodyFields: []string{"key", "email", "first_name", "last_name", "attributes"}, required: []string{"key"}},
	"permit_io.update_user":   {method: http.MethodPatch, suffix: "/users/", pathKey: "userId", bodyFields: []string{"email", "first_name", "last_name", "attributes"}, required: []string{"userId"}},
	"permit_io.delete_user":   {method: http.MethodDelete, suffix: "/users/", pathKey: "userId", required: []string{"userId"}, emptySuccess: true},
	"permit_io.list_tenants":  {suffix: "/tenants", queryFields: []string{"search"}},
	"permit_io.get_tenant":    {suffix: "/tenants/", pathKey: "tenantId", required: []string{"tenantId"}},
	"permit_io.create_tenant": {method: http.MethodPost, suffix: "/tenants", bodyFields: []string{"key", "name", "description", "attributes"}, required: []string{"key", "name"}},
	"permit_io.update_tenant": {method: http.MethodPatch, suffix: "/tenants/", pathKey: "tenantId", bodyFields: []string{"name", "description", "attributes"}, required: []string{"tenantId"}},
	"permit_io.delete_tenant": {method: http.MethodDelete, suffix: "/tenants/", pathKey: "tenantId", required: []string{"tenantId"}, emptySuccess: true},
	"permit_io.list_role_assignments": {
		suffix:      "/role_assignments",
		queryFields: []string{"user", "role", "tenant", "resource", "resourceInstance", "detailed"},
	},
	"permit_io.assign_role": {
		method: http.MethodPost, suffix: "/role_assignments",
		bodyFields: []string{"user", "role", "tenant", "resource_instance"},
		required:   []string{"user", "role"},
	},
	"permit_io.unassign_role": {
		method: http.MethodDelete, suffix: "/role_assignments",
		bodyFields: []string{"user", "role", "tenant", "resource_instance"},
		required:   []string{"user", "role"}, emptySuccess: true,
	},
}

func (e *permitIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := permitIORoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Permit.io", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential permitIOCredential
	_ = json.Unmarshal([]byte(req.Credentials), &credential)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	projectID := providers.ProviderOptionalString(input, "projectId")
	if projectID == "" {
		projectID = strings.TrimSpace(credential.Metadata.ProjectID)
	}
	environmentID := providers.ProviderOptionalString(input, "environmentId")
	if environmentID == "" {
		environmentID = strings.TrimSpace(credential.Metadata.EnvironmentID)
	}
	if projectID == "" || environmentID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Permit.io projectId and environmentId are required for this API key scope.")
	}
	path := "/v2/facts/" + providers.JSEncode(projectID) + "/" + providers.JSEncode(environmentID) + route.suffix
	if route.pathKey != "" {
		id, _ := providers.ProviderInputString(input, route.pathKey)
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	if n, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(n))
	}
	if n, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
		return nil, err
	} else if ok {
		query.Set("per_page", strconv.Itoa(n))
	}
	for _, field := range route.queryFields {
		name := field
		if field == "resourceInstance" {
			name = "resource_instance"
		}
		value := input[field]
		if text, ok := value.(string); ok {
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				query.Set(name, trimmed)
			}
			continue
		}
		if flag, ok := value.(bool); ok {
			query.Set(name, strconv.FormatBool(flag))
		}
	}
	if slices.Contains(route.queryFields, "detailed") {
		query.Set("include_total_count", "true")
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	var body any
	if len(route.bodyFields) > 0 {
		fields := map[string]any{}
		for _, key := range route.bodyFields {
			if value := input[key]; value != nil {
				fields[key] = value
			}
		}
		body = fields
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(permitIOErrorMessage(payload, status), secret)
		if status == http.StatusNotFound || status == http.StatusUnprocessableEntity ||
			status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if route.emptySuccess {
		return map[string]any{"ok": true}, nil
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func permitIOErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Permit.io request failed with HTTP " + strconv.Itoa(status) + "."
}
