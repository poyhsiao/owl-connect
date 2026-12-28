package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	zerotierV1URL     = "https://api.zerotier.com/api/v1"
	zerotierV2URL     = "https://central.zerotier.com/api/v2"
	zerotierV2BetaURL = "https://central.zerotier.com/api/v2beta"
)

type zerotierCredential struct {
	APIVersion string `json:"apiVersion"`
	APIKey     string `json:"apiKey"`
	OrgID      string `json:"orgId"`
}

type zerotierRoute struct {
	Version  string
	Method   string
	Path     string
	Query    map[string]string
	QueryCSV map[string]string
	Body     string
	Output   string
	Beta     bool
}

var zerotierRoutes = map[string]zerotierRoute{
	// v1-only (Legacy Central)
	"zerotier.get_status":                   {Version: "v1", Path: "/status", Output: "result"},
	"zerotier.get_random_token":             {Version: "v1", Path: "/randomToken", Output: "result"},
	"zerotier.list_org_members":             {Version: "v1", Path: "/org/{orgId}/user", Output: "list"},
	"zerotier.list_invitations":             {Version: "v1", Path: "/org-invitation", Output: "list"},
	"zerotier.create_invitation":            {Version: "v1", Method: http.MethodPost, Path: "/org-invitation", Body: "email", Output: "result"},
	"zerotier.get_invitation":               {Version: "v1", Path: "/org-invitation/{invitationId}", Output: "result"},
	"zerotier.accept_invitation":            {Version: "v1", Method: http.MethodPost, Path: "/org-invitation/{invitationId}", Body: "empty", Output: "result"},
	"zerotier.decline_invitation":           {Version: "v1", Method: http.MethodDelete, Path: "/org-invitation/{invitationId}", Output: "status"},
	"zerotier.get_user":                     {Version: "v1", Path: "/user/{userId}", Output: "result"},
	"zerotier.update_user":                  {Version: "v1", Method: http.MethodPost, Path: "/user/{userId}", Body: "update_user", Output: "result"},
	"zerotier.delete_user":                  {Version: "v1", Method: http.MethodDelete, Path: "/user/{userId}", Output: "status"},
	"zerotier.add_user_token":               {Version: "v1", Method: http.MethodPost, Path: "/user/{userId}/token", Body: "user_token", Output: "result"},
	"zerotier.delete_user_token":            {Version: "v1", Method: http.MethodDelete, Path: "/user/{userId}/token/{tokenName}", Output: "status"},
	"zerotier.set_network_user_permissions": {Version: "v1", Method: http.MethodPost, Path: "/network/{networkId}/users", Body: "network_permissions", Output: "result"},

	// v2-only (New Central)
	"zerotier.list_orgs": {Version: "v2", Path: "/org", QueryCSV: map[string]string{
		"permission-check": "permissionCheck", "latest": "latest",
	}, Query: map[string]string{"stats": "stats"}, Output: "list"},
	"zerotier.list_network_groups": {Version: "v2", Path: "/network-group", Query: map[string]string{
		"org-id": "orgId", "stats": "stats",
	}, QueryCSV: map[string]string{"permission-check": "permissionCheck"}, Output: "list"},
	"zerotier.get_network_group":           {Version: "v2", Path: "/network-group/{networkGroupId}", Output: "result"},
	"zerotier.create_network_group":        {Version: "v2", Method: http.MethodPost, Path: "/org/{orgId}/network-group", Body: "name_description", Output: "result"},
	"zerotier.update_network_group":        {Version: "v2", Method: http.MethodPost, Path: "/network-group/{networkGroupId}", Body: "name_description", Output: "result"},
	"zerotier.delete_network_group":        {Version: "v2", Method: http.MethodDelete, Path: "/network-group/{networkGroupId}", Output: "status"},
	"zerotier.list_network_group_networks": {Version: "v2", Path: "/network-group/{networkGroupId}/network", Query: map[string]string{"stats": "stats"}, QueryCSV: map[string]string{"permission-check": "permissionCheck"}, Output: "list"},
	"zerotier.get_iam":                     {Version: "v2", Path: "/{resourceType:resourceType}/{resourceId}/iam", Output: "list"},
	"zerotier.add_iam":                     {Version: "v2", Method: http.MethodPost, Path: "/{resourceType:resourceType}/{resourceId}/iam", Body: "iam_assignment", Output: "status"},
	"zerotier.replace_iam":                 {Version: "v2", Method: http.MethodPut, Path: "/{resourceType:resourceType}/{resourceId}/iam", Body: "assignments", Output: "status"},
	"zerotier.remove_iam":                  {Version: "v2", Method: http.MethodDelete, Path: "/{resourceType:resourceType}/{resourceId}/iam", Body: "iam_assignment", Output: "status"},
	"zerotier.get_org_iam_tree":            {Version: "v2", Path: "/org/{orgId}/iam-tree", Output: "result"},
	"zerotier.search_principals":           {Version: "v2", Path: "/org/{orgId}/principal", Query: map[string]string{"search": "search"}, QueryCSV: map[string]string{"principal-type": "principalType"}, Output: "list"},
	"zerotier.invite_users":                {Version: "v2", Method: http.MethodPost, Path: "/org/{orgId}/invite-users", Body: "emails", Output: "result"},
	"zerotier.get_org_subscription":        {Version: "v2", Path: "/org/{orgId}/subscription", Output: "result"},
	"zerotier.list_service_accounts":       {Version: "v2", Path: "/org/{orgId}/service-account", Output: "list"},
	"zerotier.create_service_account":      {Version: "v2", Method: http.MethodPost, Path: "/org/{orgId}/service-account", Body: "create_service_account", Output: "result"},
	"zerotier.get_service_account":         {Version: "v2", Path: "/service-account/{serviceAccountId}", Output: "result"},
	"zerotier.update_service_account":      {Version: "v2", Method: http.MethodPost, Path: "/service-account/{serviceAccountId}", Body: "name_description", Output: "result"},
	"zerotier.delete_service_account":      {Version: "v2", Method: http.MethodDelete, Path: "/service-account/{serviceAccountId}", Output: "status"},
	"zerotier.create_api_key":              {Version: "v2", Method: http.MethodPost, Path: "/service-account/{serviceAccountId}/api-key", Body: "create_api_key", Output: "result"},
	"zerotier.get_api_key":                 {Version: "v2", Path: "/api-key/{apiKeyId}", Output: "result"},
	"zerotier.update_api_key":              {Version: "v2", Method: http.MethodPost, Path: "/api-key/{apiKeyId}", Body: "description", Output: "result"},
	"zerotier.delete_api_key":              {Version: "v2", Method: http.MethodDelete, Path: "/api-key/{apiKeyId}", Output: "status"},
	"zerotier.list_webhooks":               {Version: "v2", Path: "/org/{orgId}/webhook", Output: "list"},
	"zerotier.create_webhook":              {Version: "v2", Method: http.MethodPost, Path: "/org/{orgId}/webhook", Body: "create_webhook", Output: "result"},
	"zerotier.get_webhook":                 {Version: "v2", Path: "/webhook/{webhookId}", Output: "result"},
	"zerotier.update_webhook":              {Version: "v2", Method: http.MethodPost, Path: "/webhook/{webhookId}", Body: "update_webhook", Output: "result"},
	"zerotier.delete_webhook":              {Version: "v2", Method: http.MethodDelete, Path: "/webhook/{webhookId}", Output: "status"},
	"zerotier.rotate_webhook_secret":       {Version: "v2", Method: http.MethodPost, Path: "/webhook/{webhookId}/rotate-secret", Body: "overlap_hours", Output: "result"},
	"zerotier.delete_webhook_secret":       {Version: "v2", Method: http.MethodDelete, Path: "/webhook-secret/{webhookSecretId}", Output: "status"},
	"zerotier.check_permissions":           {Version: "v2", Method: http.MethodPost, Path: "/user/check-permissions", Body: "checks", Output: "list"},
	"zerotier.update_current_user":         {Version: "v2", Method: http.MethodPost, Path: "/user", Body: "current_user", Output: "result"},
	"zerotier.delete_current_user":         {Version: "v2", Method: http.MethodDelete, Path: "/user", Output: "status"},
	"zerotier.add_members":                 {Version: "v2", Method: http.MethodPost, Path: "/network/{networkId}/member", Body: "members", Output: "list"},
	"zerotier.remove_members":              {Version: "v2", Method: http.MethodDelete, Path: "/network/{networkId}/member", Body: "device_id_objects", Output: "status"},
	"zerotier.authorize_members":           {Version: "v2", Method: http.MethodPost, Path: "/network/{networkId}/member/authorize", Body: "device_ids", Output: "status"},
	"zerotier.deauthorize_members":         {Version: "v2", Method: http.MethodPost, Path: "/network/{networkId}/member/de-authorize", Body: "device_ids", Output: "status"},
	"zerotier.reject_members":              {Version: "v2", Method: http.MethodPost, Path: "/network/{networkId}/member/reject", Body: "device_ids", Output: "status"},
	"zerotier.reject_member":               {Version: "v2", Method: http.MethodPost, Path: "/network/{networkId}/member/{memberId}/reject", Body: "empty", Output: "result"},
	"zerotier.get_flow_rules":              {Version: "v2", Path: "/network/{networkId}/flow-rule", Output: "result", Beta: true},
	"zerotier.update_flow_rules":           {Version: "v2", Method: http.MethodPost, Path: "/network/{networkId}/flow-rule", Body: "flow_rules", Output: "result", Beta: true},
}

var zerotierSharedActions = map[string]bool{
	"zerotier.list_networks": true, "zerotier.get_network": true, "zerotier.create_network": true,
	"zerotier.update_network": true, "zerotier.delete_network": true, "zerotier.list_members": true,
	"zerotier.get_member": true, "zerotier.update_member": true, "zerotier.delete_member": true,
	"zerotier.authorize_member": true, "zerotier.deauthorize_member": true, "zerotier.get_org": true,
}

type zerotierExecutor struct {
	client  *http.Client
	baseV1  string
	baseV2  string
	baseV2B string
}

func NewZerotierExecutor() *zerotierExecutor {
	return &zerotierExecutor{client: http.DefaultClient}
}

func (e *zerotierExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !zerotierSharedActions[req.ActionID] {
		if _, ok := zerotierRoutes[req.ActionID]; !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	}
	credential, err := zerotierReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	if zerotierSharedActions[req.ActionID] {
		return e.executeShared(ctx, client, credential, req)
	}
	route, ok := zerotierRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if route.Version != credential.APIVersion {
		return nil, contract.Errorf(contract.ErrInvalidInput, "This action requires a %s ZeroTier connection; the connection is configured for %s.", route.Version, credential.APIVersion)
	}
	body, err := zerotierBuildBody(route.Body, req.Input, credential)
	if err != nil {
		return nil, err
	}
	return e.call(ctx, client, credential, zerotierCallSpec{
		Method: route.Method, Path: route.Path, Query: route.Query,
		QueryCSV: route.QueryCSV, Body: body, Output: route.Output, Beta: route.Beta,
	}, req.Input)
}

type zerotierCallSpec struct {
	Method   string
	Path     string
	Query    map[string]string
	QueryCSV map[string]string
	Body     any
	Output   string
	Beta     bool
}

func (e *zerotierExecutor) call(ctx context.Context, client *http.Client, credential zerotierCredential, spec zerotierCallSpec, input map[string]any) (any, error) {
	path, err := zerotierExpandPath(spec.Path, input, credential)
	if err != nil {
		return nil, err
	}
	base := e.baseV1
	if credential.APIVersion == "v2" {
		base = e.baseV2
		if spec.Beta {
			base = e.baseV2B
		}
	}
	if base == "" {
		base = map[bool]string{true: zerotierV2BetaURL, false: zerotierV2URL}[spec.Beta]
		if credential.APIVersion == "v1" {
			base = zerotierV1URL
		}
	}
	query := url.Values{}
	for queryKey, inputKey := range spec.Query {
		value := zerotierStringValue(input[inputKey])
		if value != "" {
			query.Set(queryKey, value)
		}
	}
	for queryKey, inputKey := range spec.QueryCSV {
		items, _ := input[inputKey].([]any)
		for _, item := range items {
			if text := zerotierStringValue(item); text != "" {
				query.Add(queryKey, text)
			}
		}
	}
	requestURL := base + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	method := spec.Method
	if method == "" {
		method = http.MethodGet
	}
	auth := "token " + credential.APIKey
	if credential.APIVersion == "v2" {
		auth = "Bearer " + credential.APIKey
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: method, URL: requestURL, Body: spec.Body,
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json", "authorization": auth},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(zerotierStatusError(status, raw), credential.APIKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	switch spec.Output {
	case "list":
		return zerotierListOutput(payload), nil
	case "status":
		return map[string]any{"ok": true, "result": payload}, nil
	default:
		return map[string]any{"result": payload}, nil
	}
}

func (e *zerotierExecutor) executeShared(ctx context.Context, client *http.Client, credential zerotierCredential, req contract.ExecuteRequest) (any, error) {
	input := req.Input
	path, networkErr := zerotierPathParamErr(input, "networkId")
	if !map[string]bool{"zerotier.list_networks": true, "zerotier.get_org": true, "zerotier.create_network": true}[req.ActionID] && networkErr != nil {
		return nil, networkErr
	}
	switch req.ActionID {
	case "zerotier.list_networks":
		if credential.APIVersion == "v2" {
			orgID := zerotierStringValue(input["orgId"])
			if orgID == "" {
				orgID = credential.OrgID
			}
			callInput := map[string]any{"org-id": orgID, "stats": input["stats"], "permissionCheck": input["permissionCheck"]}
			return e.call(ctx, client, credential, zerotierCallSpec{
				Path: "/network", Query: map[string]string{"org-id": "org-id", "stats": "stats"},
				QueryCSV: map[string]string{"permission-check": "permissionCheck"}, Output: "list",
			}, callInput)
		}
		if input["orgId"] != nil || input["stats"] != nil || input["permissionCheck"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "orgId, stats, and permissionCheck are v2 only; v1 GET /network lists every network the token can access.")
		}
		return e.call(ctx, client, credential, zerotierCallSpec{Path: "/network", Output: "list"}, input)
	case "zerotier.get_network":
		if networkErr != nil {
			return nil, networkErr
		}
		return e.call(ctx, client, credential, zerotierCallSpec{Path: "/network/" + path, Output: "result"}, input)
	case "zerotier.create_network":
		if credential.APIVersion == "v2" {
			groupID, err := providers.ProviderInputString(input, "networkGroupId")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "networkGroupId is required for v2.")
			}
			segment, err := zerotierSegment(groupID, "networkGroupId")
			if err != nil {
				return nil, err
			}
			body := zerotierCompact(map[string]any{"name": input["name"], "description": input["description"], "config": input["config"]})
			if body["name"] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
			}
			return e.call(ctx, client, credential, zerotierCallSpec{
				Method: http.MethodPost, Path: "/network-group/" + segment + "/network", Body: body, Output: "result",
			}, input)
		}
		if input["networkGroupId"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "networkGroupId is v2 only; v1 networks have no network group.")
		}
		config := zerotierObject(input["config"])
		if name := zerotierStringValue(input["name"]); name != "" {
			config["name"] = name
		}
		return e.call(ctx, client, credential, zerotierCallSpec{
			Method: http.MethodPost, Path: "/network",
			Body: zerotierCompact(map[string]any{"config": config, "description": input["description"]}), Output: "result",
		}, input)
	case "zerotier.update_network":
		if credential.APIVersion == "v2" {
			body := zerotierCompact(map[string]any{"name": input["name"], "description": input["description"], "config": input["config"]})
			return e.call(ctx, client, credential, zerotierCallSpec{
				Method: http.MethodPost, Path: "/network/" + path, Body: body, Output: "result",
			}, input)
		}
		config := zerotierObject(input["config"])
		if name := zerotierStringValue(input["name"]); name != "" {
			config["name"] = name
		}
		return e.call(ctx, client, credential, zerotierCallSpec{
			Method: http.MethodPost, Path: "/network/" + path,
			Body: zerotierCompact(map[string]any{"config": config, "description": input["description"]}), Output: "result",
		}, input)
	case "zerotier.delete_network":
		return e.call(ctx, client, credential, zerotierCallSpec{Method: http.MethodDelete, Path: "/network/" + path, Output: "status"}, input)
	case "zerotier.list_members":
		return e.call(ctx, client, credential, zerotierCallSpec{Path: "/network/" + path + "/member", Output: "list"}, input)
	case "zerotier.get_member":
		member, err := zerotierPathParamErr(input, "memberId")
		if err != nil {
			return nil, err
		}
		return e.call(ctx, client, credential, zerotierCallSpec{Path: "/network/" + path + "/member/" + member, Output: "result"}, input)
	case "zerotier.update_member":
		member, err := zerotierPathParamErr(input, "memberId")
		if err != nil {
			return nil, err
		}
		memberPath := "/network/" + path + "/member/" + member
		if credential.APIVersion == "v2" {
			if input["authorized"] != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "authorized is not supported by the v2 member update; use authorize_member or deauthorize_member.")
			}
			if input["ipAssignments"] != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ipAssignments is v1 only; use ipv4Assignments/ipv6Assignments on v2.")
			}
			body := zerotierCompact(map[string]any{
				"name": input["name"], "description": input["description"], "activeBridge": input["activeBridge"],
				"noAutoAssignIps": input["noAutoAssignIps"], "ipv4Assignments": input["ipv4Assignments"],
				"ipv6Assignments": input["ipv6Assignments"],
			})
			return e.call(ctx, client, credential, zerotierCallSpec{Method: http.MethodPost, Path: memberPath, Body: body, Output: "result"}, input)
		}
		if input["ipv4Assignments"] != nil || input["ipv6Assignments"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ipv4Assignments/ipv6Assignments are v2 only; use ipAssignments on v1.")
		}
		config := zerotierCompact(map[string]any{
			"authorized": input["authorized"], "activeBridge": input["activeBridge"],
			"noAutoAssignIps": input["noAutoAssignIps"], "ipAssignments": input["ipAssignments"],
		})
		body := zerotierCompact(map[string]any{"name": input["name"], "description": input["description"], "config": config})
		return e.call(ctx, client, credential, zerotierCallSpec{Method: http.MethodPost, Path: memberPath, Body: body, Output: "result"}, input)
	case "zerotier.delete_member":
		memberID, err := providers.ProviderInputString(input, "memberId")
		if err != nil {
			return nil, err
		}
		if credential.APIVersion == "v2" {
			return e.call(ctx, client, credential, zerotierCallSpec{
				Method: http.MethodDelete, Path: "/network/" + path + "/member",
				Body: []any{map[string]any{"deviceId": memberID}}, Output: "status",
			}, input)
		}
		member, err := zerotierSegment(memberID, "memberId")
		if err != nil {
			return nil, err
		}
		return e.call(ctx, client, credential, zerotierCallSpec{Method: http.MethodDelete, Path: "/network/" + path + "/member/" + member, Output: "status"}, input)
	case "zerotier.authorize_member", "zerotier.deauthorize_member":
		member, err := zerotierPathParamErr(input, "memberId")
		if err != nil {
			return nil, err
		}
		memberPath := "/network/" + path + "/member/" + member
		authorized := req.ActionID == "zerotier.authorize_member"
		if credential.APIVersion == "v2" {
			suffix := "/de-authorize"
			if authorized {
				suffix = "/authorize"
			}
			return e.call(ctx, client, credential, zerotierCallSpec{
				Method: http.MethodPost, Path: memberPath + suffix, Body: map[string]any{}, Output: "result",
			}, input)
		}
		return e.call(ctx, client, credential, zerotierCallSpec{
			Method: http.MethodPost, Path: memberPath,
			Body: map[string]any{"config": map[string]any{"authorized": authorized}}, Output: "result",
		}, input)
	case "zerotier.get_org":
		if credential.APIVersion == "v2" {
			orgID := zerotierStringValue(input["orgId"])
			if orgID == "" {
				orgID = credential.OrgID
			}
			if orgID == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "orgId is required for v2 (no credential orgId configured either).")
			}
			segment, err := zerotierSegment(orgID, "orgId")
			if err != nil {
				return nil, err
			}
			return e.call(ctx, client, credential, zerotierCallSpec{Path: "/org/" + segment, Output: "result"}, input)
		}
		orgPath := "/org"
		if orgID := zerotierStringValue(input["orgId"]); orgID != "" {
			segment, err := zerotierSegment(orgID, "orgId")
			if err != nil {
				return nil, err
			}
			orgPath += "/" + segment
		}
		return e.call(ctx, client, credential, zerotierCallSpec{Path: orgPath, Output: "result"}, input)
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func zerotierReadCredential(raw string) (zerotierCredential, error) {
	var credential zerotierCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The ZeroTier Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The ZeroTier Connection credential must be a JSON object.")
	}
	credential.APIVersion = strings.ToLower(strings.TrimSpace(credential.APIVersion))
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.OrgID = strings.TrimSpace(credential.OrgID)
	if credential.APIVersion != "v1" && credential.APIVersion != "v2" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "zerotier apiVersion must be \"v1\" or \"v2\".")
	}
	if credential.APIKey == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "zerotier apiKey is required.")
	}
	return credential, nil
}

func zerotierStringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	if n, ok := providers.ProviderInteger(value); ok {
		return strconv.Itoa(n)
	}
	return ""
}

func zerotierCompact(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for k, v := range values {
		if v != nil {
			out[k] = v
		}
	}
	return out
}

func zerotierObject(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	out := make(map[string]any, len(record))
	for k, v := range record {
		out[k] = v
	}
	return out
}

func zerotierSegment(value, field string) (string, error) {
	if value == "." || value == ".." || strings.ContainsAny(value, "/\\") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a single path segment.", field)
	}
	return url.PathEscape(value), nil
}

func zerotierPathParamErr(input map[string]any, field string) (string, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	return zerotierSegment(value, field)
}

func zerotierExpandPath(template string, input map[string]any, credential zerotierCredential) (string, error) {
	parts := strings.Split(strings.TrimPrefix(template, "/"), "/")
	for i, part := range parts {
		if !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
			continue
		}
		spec := strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}")
		field := spec
		if colon := strings.IndexByte(spec, ':'); colon >= 0 {
			field = spec[colon+1:]
		}
		value := zerotierStringValue(input[field])
		if field == "orgId" && value == "" {
			value = credential.OrgID
		}
		if field == "resourceType" {
			if value != "org" && value != "network-group" && value != "network" {
				return "", contract.Errorf(contract.ErrInvalidInput, "resourceType must be \"org\", \"network-group\", or \"network\".")
			}
			parts[i] = value
			continue
		}
		if value == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
		segment, err := zerotierSegment(value, field)
		if err != nil {
			return "", err
		}
		parts[i] = segment
	}
	return "/" + strings.Join(parts, "/"), nil
}

func zerotierStatusError(status int, raw []byte) error {
	object, _ := providers.ProviderJSONValue(raw)
	record, _ := object.(map[string]any)
	message := ""
	if record != nil {
		message, _ = record["message"].(string)
		if message == "" {
			message = providers.ProviderJSONErrorMessage(raw, "message")
		}
		if details, ok := record["details"].([]any); ok {
			var parts []string
			for _, item := range details {
				entry, ok := item.(map[string]any)
				if !ok {
					continue
				}
				reason, _ := entry["message"].(string)
				if reason == "" {
					continue
				}
				if field, _ := entry["field"].(string); field != "" {
					parts = append(parts, field+": "+reason)
				} else {
					parts = append(parts, reason)
				}
			}
			if len(parts) > 0 {
				if message == "" {
					message = "ZeroTier request failed"
				}
				message += ": " + strings.Join(parts, "; ")
			}
		}
	}
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = fmt.Sprintf("ZeroTier request failed with status %d", status)
	}
	if status >= 400 && status <= 404 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func zerotierListOutput(payload any) map[string]any {
	if payload == nil {
		return map[string]any{"items": []any{}}
	}
	if items, ok := payload.([]any); ok {
		return map[string]any{"items": items}
	}
	if object, ok := payload.(map[string]any); ok {
		if items, ok := object["items"].([]any); ok {
			return map[string]any{"items": items, "stats": object["stats"]}
		}
	}
	return map[string]any{"items": []any{payload}}
}

func zerotierRequiredStringSlice(input map[string]any, name string) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		out = append(out, text)
	}
	return out, nil
}

func zerotierBuildBody(kind string, input map[string]any, credential zerotierCredential) (any, error) {
	if kind == "" {
		return nil, nil
	}
	compact := zerotierCompact
	switch kind {
	case "empty":
		return map[string]any{}, nil
	case "email":
		value, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		return map[string]any{"email": value}, nil
	case "update_user":
		return compact(map[string]any{"displayName": input["displayName"], "smsNumber": input["smsNumber"]}), nil
	case "user_token":
		name, err := providers.ProviderInputString(input, "tokenName")
		if err != nil {
			return nil, err
		}
		token, err := providers.ProviderInputString(input, "token")
		if err != nil {
			return nil, err
		}
		return map[string]any{"tokenName": name, "token": token}, nil
	case "network_permissions":
		id, err := providers.ProviderInputString(input, "userId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": id, "r": input["read"] == true, "a": input["authorize"] == true, "m": input["modify"] == true, "d": input["delete"] == true}, nil
	case "name_description":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{"name": name, "description": input["description"]}), nil
	case "description":
		return compact(map[string]any{"description": input["description"]}), nil
	case "iam_assignment":
		principal, err := providers.ProviderInputString(input, "principal")
		if err != nil {
			return nil, err
		}
		roles, err := zerotierRequiredStringSlice(input, "roles")
		if err != nil {
			return nil, err
		}
		return []any{map[string]any{"principal": principal, "roles": roles}}, nil
	case "assignments":
		items, ok := input["assignments"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "assignments must be an array of objects.")
		}
		return items, nil
	case "emails":
		emails, err := zerotierRequiredStringSlice(input, "emails")
		if err != nil {
			return nil, err
		}
		return map[string]any{"emails": emails}, nil
	case "create_service_account":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{"id": id, "name": name, "description": input["description"]}), nil
	case "create_api_key":
		expires, err := providers.ProviderInputString(input, "expires")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{"expires": expires, "description": input["description"]}), nil
	case "create_webhook":
		webhookURL, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		events, err := zerotierRequiredStringSlice(input, "eventList")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{"url": webhookURL, "eventList": events, "description": input["description"]}), nil
	case "update_webhook":
		events, _ := input["eventList"].([]any)
		return compact(map[string]any{
			"url": input["url"], "eventList": events, "description": input["description"],
		}), nil
	case "overlap_hours":
		return compact(map[string]any{"overlapHours": input["overlapHours"]}), nil
	case "checks":
		if items, ok := input["checks"].([]any); ok {
			return items, nil
		}
		return []any{}, nil
	case "current_user":
		return compact(map[string]any{"firstName": input["firstName"], "lastName": input["lastName"]}), nil
	case "members":
		items, ok := input["members"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "members must be an array of objects.")
		}
		return items, nil
	case "device_id_objects":
		ids, err := zerotierRequiredStringSlice(input, "deviceIds")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(ids))
		for _, id := range ids {
			out = append(out, map[string]any{"deviceId": id})
		}
		return out, nil
	case "device_ids":
		ids, err := zerotierRequiredStringSlice(input, "deviceIds")
		if err != nil {
			return nil, err
		}
		return ids, nil
	case "flow_rules":
		kind, err := providers.ProviderInputString(input, "kind")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{"kind": kind, "config": input["config"]}), nil
	}
	return nil, nil
}
