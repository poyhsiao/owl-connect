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

const keygenBaseURL = "https://api.keygen.sh/v1/accounts"

type keygenCredential struct {
	APIKey   string         `json:"apiKey"`
	Account  string         `json:"account"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

type keygenSpec struct {
	method       string
	path         []string
	kind         string
	resourceType string
	idField      string
	idsField     string
	metaField    string
	noAuth       bool
}

func keygenSpecs() map[string]keygenSpec {
	resources := []struct{ path, singular string }{
		{"products", "product"},
		{"entitlements", "entitlement"},
		{"groups", "group"},
		{"policies", "policy"},
		{"users", "user"},
		{"licenses", "license"},
		{"machines", "machine"},
		{"components", "component"},
		{"processes", "process"},
	}
	specs := map[string]keygenSpec{
		"keygen.whoami":                      {method: http.MethodGet, path: []string{"me"}, kind: "plain"},
		"keygen.list_policy_entitlements":    {method: http.MethodGet, path: []string{"policies", "{id}", "entitlements"}, kind: "relationship_list"},
		"keygen.list_license_users":          {method: http.MethodGet, path: []string{"licenses", "{id}", "users"}, kind: "relationship_list"},
		"keygen.list_license_entitlements":   {method: http.MethodGet, path: []string{"licenses", "{id}", "entitlements"}, kind: "relationship_list"},
		"keygen.attach_policy_entitlements":  {method: http.MethodPost, path: []string{"policies", "{id}", "entitlements"}, kind: "relationship_link", resourceType: "entitlements", idsField: "entitlementIds"},
		"keygen.detach_policy_entitlements":  {method: http.MethodDelete, path: []string{"policies", "{id}", "entitlements"}, kind: "relationship_link", resourceType: "entitlements", idsField: "entitlementIds"},
		"keygen.attach_license_users":        {method: http.MethodPost, path: []string{"licenses", "{id}", "users"}, kind: "relationship_link", resourceType: "users", idsField: "userIds"},
		"keygen.detach_license_users":        {method: http.MethodDelete, path: []string{"licenses", "{id}", "users"}, kind: "relationship_link", resourceType: "users", idsField: "userIds"},
		"keygen.attach_license_entitlements": {method: http.MethodPost, path: []string{"licenses", "{id}", "entitlements"}, kind: "relationship_link", resourceType: "entitlements", idsField: "entitlementIds"},
		"keygen.detach_license_entitlements": {method: http.MethodDelete, path: []string{"licenses", "{id}", "entitlements"}, kind: "relationship_link", resourceType: "entitlements", idsField: "entitlementIds"},
		"keygen.change_license_policy":       {method: http.MethodPut, path: []string{"licenses", "{id}", "policy"}, kind: "relationship_change", resourceType: "policies", idField: "policyId"},
		"keygen.change_license_owner":        {method: http.MethodPut, path: []string{"licenses", "{id}", "owner"}, kind: "relationship_change", resourceType: "users", idField: "userId"},
		"keygen.change_license_group":        {method: http.MethodPut, path: []string{"licenses", "{id}", "group"}, kind: "relationship_change", resourceType: "groups", idField: "groupId"},
		"keygen.change_machine_owner":        {method: http.MethodPut, path: []string{"machines", "{id}", "owner"}, kind: "relationship_change", resourceType: "users", idField: "userId"},
		"keygen.change_machine_group":        {method: http.MethodPut, path: []string{"machines", "{id}", "group"}, kind: "relationship_change", resourceType: "groups", idField: "groupId"},
		"keygen.change_user_group":           {method: http.MethodPut, path: []string{"users", "{id}", "group"}, kind: "relationship_change", resourceType: "groups", idField: "groupId"},
		"keygen.validate_license_by_id":      {method: http.MethodPost, path: []string{"licenses", "{id}", "actions", "validate"}, kind: "validate"},
		"keygen.validate_license_key":        {method: http.MethodPost, path: []string{"licenses", "actions", "validate-key"}, kind: "validate_key", noAuth: true},
		"keygen.revoke_license":              {method: http.MethodDelete, path: []string{"licenses", "{id}", "actions", "revoke"}, kind: "deleted"},
		"keygen.increment_license_usage":     {method: http.MethodPost, path: []string{"licenses", "{id}", "actions", "increment-usage"}, kind: "meta", metaField: "increment"},
		"keygen.decrement_license_usage":     {method: http.MethodPost, path: []string{"licenses", "{id}", "actions", "decrement-usage"}, kind: "meta", metaField: "decrement"},
	}
	for _, action := range []string{"ban", "unban"} {
		specs["keygen."+action+"_user"] = keygenSpec{method: http.MethodPost, path: []string{"users", "{id}", "actions", action}, kind: "plain"}
	}
	for _, action := range []string{"suspend", "reinstate", "renew", "check-in", "reset-usage"} {
		name := strings.ReplaceAll(action, "-", "_")
		if action == "reset-usage" {
			name = "reset_license_usage"
		} else {
			name += "_license"
		}
		specs["keygen."+name] = keygenSpec{method: http.MethodPost, path: []string{"licenses", "{id}", "actions", action}, kind: "plain"}
	}
	specs["keygen.ping_machine"] = keygenSpec{method: http.MethodPost, path: []string{"machines", "{id}", "actions", "ping"}, kind: "plain"}
	specs["keygen.reset_machine_heartbeat"] = keygenSpec{method: http.MethodPost, path: []string{"machines", "{id}", "actions", "reset"}, kind: "plain"}
	specs["keygen.ping_process"] = keygenSpec{method: http.MethodPost, path: []string{"processes", "{id}", "actions", "ping"}, kind: "plain"}

	for _, resource := range resources {
		specs["keygen.list_"+resource.path] = keygenSpec{method: http.MethodGet, path: []string{resource.path}, kind: "list"}
		specs["keygen.retrieve_"+resource.singular] = keygenSpec{method: http.MethodGet, path: []string{resource.path, "{id}"}, kind: "plain"}
		createName, deleteName := "create", "delete"
		if resource.singular == "machine" {
			createName, deleteName = "activate", "deactivate"
		}
		specs["keygen."+createName+"_"+resource.singular] = keygenSpec{method: http.MethodPost, path: []string{resource.path}, kind: "resource_create", resourceType: resource.path}
		specs["keygen.update_"+resource.singular] = keygenSpec{method: http.MethodPatch, path: []string{resource.path, "{id}"}, kind: "resource_update", resourceType: resource.path}
		specs["keygen."+deleteName+"_"+resource.singular] = keygenSpec{method: http.MethodDelete, path: []string{resource.path, "{id}"}, kind: "deleted"}
	}

	return specs
}

// keygenExecutor implements the Keygen JSON:API resource, relationship and license actions.
type keygenExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKeygenExecutor() *keygenExecutor {
	return &keygenExecutor{client: http.DefaultClient, baseURL: keygenBaseURL}
}

func (e *keygenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := keygenSpecs()[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	account, err := keygenAccount(req.Credentials)
	if err != nil {
		return nil, err
	}
	secret := ""
	headers := map[string]string{"Accept": "application/vnd.api+json"}
	if !spec.noAuth {
		auth, key, err := providers.ResolveAPIKeySecret(req.Credentials, "Keygen", providers.APIKeyHeader("Authorization", "Bearer "))
		if err != nil {
			return nil, err
		}
		headers[auth.HeaderName] = auth.HeaderValue
		secret = key
	}

	path := make([]string, 0, len(spec.path)+1)
	path = append(path, providers.JSEncode(account))
	for _, segment := range spec.path {
		if segment == "{id}" {
			id, err := providers.ProviderInputString(req.Input, "id")
			if err != nil {
				return nil, err
			}
			if id == "." || id == ".." {
				return nil, contract.Errorf(contract.ErrInvalidInput, "id must not be a dot path segment.")
			}
			path = append(path, providers.JSEncode(id))
		} else {
			path = append(path, providers.JSEncode(segment))
		}
	}

	query := url.Values{}
	var body any
	switch spec.kind {
	case "list":
		keygenListQuery(req.Input, query)
	case "relationship_list":
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		if size, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			if size < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be at least 1.")
			}
			query.Set("page[size]", strconv.Itoa(size))
		}
		if cursor := providers.ProviderOptionalString(req.Input, "pageCursor"); cursor != "" {
			query.Set("page[cursor]", cursor)
		}
	case "resource_create":
		if _, ok := req.Input["attributes"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "attributes must be an object.")
		}
		body = keygenResourceBody(spec.resourceType, "", req.Input)
	case "resource_update":
		body = keygenResourceBody(spec.resourceType, providers.ProviderStringOrEmpty(req.Input["id"]), req.Input)
	case "relationship_link":
		ids, ok := req.Input[spec.idsField].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", spec.idsField)
		}
		linkage := make([]any, 0, len(ids))
		for _, item := range ids {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", spec.idsField)
			}
			linkage = append(linkage, map[string]any{"type": spec.resourceType, "id": text})
		}
		body = map[string]any{"data": linkage}
	case "relationship_change":
		target, err := providers.ProviderInputString(req.Input, spec.idField)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"data": map[string]any{"type": spec.resourceType, "id": target}}
	case "meta":
		value, ok, err := providers.ProviderOptionalInt(req.Input, spec.metaField)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", spec.metaField)
		}
		if value < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be at least 1.", spec.metaField)
		}
		body = map[string]any{"meta": map[string]any{spec.metaField: value}}
	case "validate", "validate_key":
		if spec.kind == "validate_key" {
			if _, err := providers.ProviderInputString(req.Input, "key"); err != nil {
				return nil, err
			}
		}
		body = keygenValidationBody(req.Input)
	}

	if body != nil {
		headers["Content-Type"] = "application/vnd.api+json"
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.Join(path, "/")
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: spec.method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, keygenStatusError(raw, status, secret)
	}
	if status < 200 || status >= 300 {
		return nil, keygenStatusError(raw, status, secret)
	}
	if spec.kind == "deleted" {
		return map[string]any{"deleted": true, "data": payload}, nil
	}

	return payload, nil
}

func keygenAccount(credentials string) (string, error) {
	var credential keygenCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Keygen Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.APIKey) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Keygen Connection credential needs an apiKey.")
	}
	account := credential.Account
	if account == "" {
		account, _ = credential.Values["account"].(string)
	}
	if account == "" {
		account, _ = credential.Metadata["account"].(string)
	}
	if strings.TrimSpace(account) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Keygen Connection needs an account ID or slug.")
	}

	return strings.TrimSpace(account), nil
}

func keygenListQuery(input map[string]any, query url.Values) {
	if number, ok, err := providers.ProviderOptionalInt(input, "pageNumber"); err == nil && ok {
		query.Set("page[number]", strconv.Itoa(number))
	}
	if size, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err == nil && ok {
		query.Set("page[size]", strconv.Itoa(size))
	}
	if include := providers.ProviderOptionalString(input, "include"); include != "" {
		query.Set("include", include)
	}
	if filter, ok := input["filter"].(map[string]any); ok {
		for key, value := range filter {
			query.Set("filter["+key+"]", keygenQueryScalar(value))
		}
	}
}

func keygenQueryScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

func keygenResourceBody(resourceType, id string, input map[string]any) map[string]any {
	data := map[string]any{"type": resourceType}
	if id != "" {
		data["id"] = id
	}
	for inputKey, outputKey := range map[string]string{"attributes": "attributes", "relationships": "relationships", "meta": "meta"} {
		if record, ok := input[inputKey].(map[string]any); ok {
			data[outputKey] = record
		}
	}

	return map[string]any{"data": data}
}

func keygenValidationBody(input map[string]any) map[string]any {
	meta := map[string]any{}
	if key := providers.ProviderOptionalString(input, "key"); key != "" {
		meta["key"] = key
	}
	if value := input["nonce"]; value != nil {
		meta["nonce"] = value
	}
	if scope, ok := input["scope"].(map[string]any); ok {
		meta["scope"] = scope
	}

	return map[string]any{"meta": meta}
}

func keygenStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		switch typed := value.(type) {
		case string:
			message = strings.TrimSpace(typed)
		case map[string]any:
			if errors, ok := typed["errors"].([]any); ok && len(errors) > 0 {
				if first, ok := errors[0].(map[string]any); ok {
					for _, field := range []string{"detail", "title", "code"} {
						if text, _ := first[field].(string); text != "" {
							message = text
							break
						}
					}
				}
			}
			if message == "" {
				for _, field := range []string{"detail", "title", "error"} {
					if text, _ := typed[field].(string); text != "" {
						message = text
						break
					}
				}
			}
		}
	}
	if message == "" {
		message = "Keygen request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
