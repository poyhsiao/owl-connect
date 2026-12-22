package devtools

import (
	"bytes"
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
	tailscaleAPIBaseURL     = "https://api.tailscale.com/api/v2"
	tailscaleDefaultTailnet = "-"
)

type tailscaleCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	Tailnet      string `json:"tailnet"`
}

type tailscaleAccessToken struct {
	accessToken string
	tokenType   string
}

type tailscaleQueryParameter struct {
	inputName     string
	parameterName string
	repeated      bool
	defaultValue  string
}

type tailscaleResponseEnvelope struct {
	bodyField string
	headers   map[string]string
}

type tailscaleInputRequirement struct {
	name string
	kind string
}

const (
	tailscaleInputString  = "string"
	tailscaleInputText    = "text"
	tailscaleInputBoolean = "boolean"
	tailscaleInputArray   = "array"
	tailscaleInputObject  = "object"
	tailscaleInputScalar  = "scalar"
	tailscaleInputAny     = "any"
)

type tailscaleOperation struct {
	name             string
	method           string
	path             string
	pathParameters   []string
	queryParameters  []tailscaleQueryParameter
	bodyFields       []string
	bodyInputName    string
	headerFields     map[string]string
	responseEnvelope *tailscaleResponseEnvelope
	requiredScopes   []string
	resolveScopes    func(map[string]any) []string
	requiredInputs   []tailscaleInputRequirement
	enums            map[string][]string
}

// tailscaleExecutor implements the Tailscale actions and the OAuth identity query.
type tailscaleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTailscaleExecutor() *tailscaleExecutor {
	return &tailscaleExecutor{client: http.DefaultClient, baseURL: tailscaleAPIBaseURL}
}

func (e *tailscaleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readTailscaleCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	operation, ok := tailscaleOperationByActionID(req.ActionID)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err := operation.validate(req.Input); err != nil {
		return nil, err
	}
	path := strings.Replace(operation.path, "/tailnet/-", "/tailnet/"+url.PathEscape(credential.Tailnet), 1)
	for _, parameter := range operation.pathParameters {
		value, err := providers.ProviderInputString(req.Input, parameter)
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "{"+parameter+"}", url.PathEscape(value), 1)
	}
	query, err := tailscaleOperationQuery(operation, req.Input)
	if err != nil {
		return nil, err
	}
	body, hasBody, err := tailscaleOperationBody(operation, req.Input)
	if err != nil {
		return nil, err
	}
	token, err := e.requestAccessToken(ctx, credential, operation.requestScopes(req.Input), false)
	if err != nil {
		return nil, err
	}

	return e.call(ctx, token, operation, req.Input, path, query, body, hasBody)
}

// QueryIdentity mints a token to prove the OAuth client, reporting the tailnet.
func (e *tailscaleExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readTailscaleCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.requestAccessToken(ctx, parsed, nil, true); err != nil {
		return "", err
	}

	return "tailscale:" + parsed.Tailnet, nil
}

func readTailscaleCredential(credentials string) (tailscaleCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return tailscaleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Tailscale Connection credential is required.")
	}
	var credential tailscaleCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return tailscaleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Tailscale Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	credential.Tailnet = strings.TrimSpace(credential.Tailnet)
	if credential.ClientID == "" {
		return tailscaleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientId is required")
	}
	if credential.ClientSecret == "" {
		return tailscaleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientSecret is required")
	}
	if credential.Tailnet == "" {
		credential.Tailnet = tailscaleDefaultTailnet
	}

	return credential, nil
}

func (e *tailscaleExecutor) requestAccessToken(ctx context.Context, credential tailscaleCredential, scopes []string, validate bool) (tailscaleAccessToken, error) {
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", credential.ClientID)
	form.Set("client_secret", credential.ClientSecret)
	if len(scopes) > 0 {
		form.Set("scope", strings.Join(scopes, " "))
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/oauth/token",
		Form:    form,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return tailscaleAccessToken{}, err
	}
	payload, parseErr := tailscaleJSONPayload(raw)
	if status < 200 || status >= 300 {
		message := tailscaleErrorMessage(payload, "Tailscale OAuth token request failed", status)
		if validate {
			return tailscaleAccessToken{}, providers.IdentityStatusError("Tailscale", status, message)
		}

		return tailscaleAccessToken{}, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return tailscaleAccessToken{}, parseErr
	}
	record, _ := payload.(map[string]any)
	accessToken, _ := record["access_token"].(string)
	if strings.TrimSpace(accessToken) == "" {
		return tailscaleAccessToken{}, contract.Errorf(contract.ErrProviderRequest, "Tailscale OAuth token response did not include an access token.")
	}
	tokenType, _ := record["token_type"].(string)
	if strings.TrimSpace(tokenType) == "" {
		tokenType = "Bearer"
	}

	return tailscaleAccessToken{accessToken: accessToken, tokenType: tokenType}, nil
}

func (e *tailscaleExecutor) call(ctx context.Context, token tailscaleAccessToken, operation tailscaleOperation, input map[string]any, path string, query url.Values, body any, hasBody bool) (any, error) {
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": token.tokenType + " " + token.accessToken,
	}
	for inputName, headerName := range operation.headerFields {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, inputName)); value != "" {
			headers[headerName] = value
		}
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  operation.method,
		URL:     target,
		Headers: headers,
	}
	if hasBody {
		call.Body = body
	}
	var responseHeader http.Header
	call.ResponseHeader = &responseHeader
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	payload, parseErr := tailscaleJSONPayload(raw)
	if status < 200 || status >= 300 {
		if parseErr != nil {
			payload = map[string]any{"message": strings.TrimSpace(string(raw))}
		}

		return nil, providers.ProviderStatusError(status, tailscaleErrorMessage(payload, "Tailscale request failed", status))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if envelope := operation.responseEnvelope; envelope != nil {
		result := map[string]any{envelope.bodyField: payload}
		for field, headerName := range envelope.headers {
			if value := responseHeader.Get(headerName); value != "" {
				result[field] = value
			} else {
				result[field] = nil
			}
		}

		return result, nil
	}

	return payload, nil
}

func tailscaleJSONPayload(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tailscale returned an invalid JSON response.")
	}

	return payload, nil
}

func tailscaleErrorMessage(payload any, fallback string, status int) string {
	record, _ := payload.(map[string]any)
	for _, field := range []string{"message", "error_description", "error"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return fmt.Sprintf("%s with HTTP %d.", fallback, status)
}

func tailscaleQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return fmt.Sprint(value)
	}
}

func tailscaleOperationQuery(operation tailscaleOperation, input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, parameter := range operation.queryParameters {
		value, ok := input[parameter.inputName]
		if !ok || value == nil {
			if parameter.defaultValue == "" {
				continue
			}
			value = parameter.defaultValue
		}
		if parameter.repeated {
			items, ok := value.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", parameter.inputName)
			}
			for _, item := range items {
				query.Add(parameter.parameterName, tailscaleQueryValue(item))
			}
			continue
		}
		query.Set(parameter.parameterName, tailscaleQueryValue(value))
	}

	return query, nil
}

func tailscaleOperationBody(operation tailscaleOperation, input map[string]any) (any, bool, error) {
	if operation.bodyInputName != "" {
		value, ok := input[operation.bodyInputName]
		if !ok || value == nil {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s is required.", operation.bodyInputName)
		}

		return value, true, nil
	}
	if len(operation.bodyFields) > 0 {
		body := make(map[string]any, len(operation.bodyFields))
		for _, field := range operation.bodyFields {
			if value, ok := input[field]; ok {
				body[field] = value
			}
		}

		return body, true, nil
	}

	return nil, false, nil
}

func (o tailscaleOperation) requestScopes(input map[string]any) []string {
	if o.resolveScopes != nil {
		return o.resolveScopes(input)
	}

	return o.requiredScopes
}

func (o tailscaleOperation) validate(input map[string]any) error {
	for _, parameter := range o.pathParameters {
		if _, err := providers.ProviderInputString(input, parameter); err != nil {
			return err
		}
	}
	for _, requirement := range o.requiredInputs {
		value, ok := input[requirement.name]
		if !ok || value == nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", requirement.name)
		}
		switch requirement.kind {
		case tailscaleInputString:
			if _, err := providers.ProviderInputString(input, requirement.name); err != nil {
				return err
			}
		case tailscaleInputText:
			if _, ok := value.(string); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", requirement.name)
			}
		case tailscaleInputBoolean:
			if _, ok := value.(bool); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", requirement.name)
			}
		case tailscaleInputArray:
			if _, ok := value.([]any); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", requirement.name)
			}
		case tailscaleInputObject:
			if _, ok := value.(map[string]any); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", requirement.name)
			}
		case tailscaleInputScalar:
			switch value.(type) {
			case string, float64, bool:
			default:
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a string, number, or boolean.", requirement.name)
			}
		}
	}
	for name, allowed := range o.enums {
		value, ok := input[name]
		if !ok || value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok || !tailscaleContains(allowed, text) {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", name, strings.Join(allowed, ", "))
		}
	}

	return nil
}

func tailscaleContains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}

	return false
}

func tailscaleOperationByActionID(actionID string) (tailscaleOperation, bool) {
	name := strings.TrimPrefix(actionID, "tailscale.")
	if name == actionID {
		return tailscaleOperation{}, false
	}
	for _, operation := range tailscaleOperations {
		if operation.name == name {
			return operation, true
		}
	}

	return tailscaleOperation{}, false
}

// tailscaleOmitScope requests no scope, letting Tailscale mint a token with
// everything the OAuth client holds. It is the fallback for operations whose
// scope depends on the credential's recorded grant, which the Go runtime does
// not carry.
func tailscaleOmitScope(map[string]any) []string { return nil }

func tailscaleSettingsScopes(input map[string]any) []string {
	settings, _ := input["settings"].(map[string]any)
	fields := make(map[string]bool, len(settings))
	for field := range settings {
		fields[field] = true
	}
	var scopes []string
	if fields["networkFlowLoggingOn"] {
		scopes = append(scopes, "logs:network")
	}
	if fields["httpsEnabled"] || fields["httpsCertificates"] {
		scopes = append(scopes, "networking_settings")
	}
	if fields["aclsExternallyManagedOn"] || fields["aclsExternalLink"] {
		scopes = append(scopes, "policy_file")
	}
	governed := map[string]bool{
		"networkFlowLoggingOn": true, "httpsEnabled": true, "httpsCertificates": true,
		"aclsExternallyManagedOn": true, "aclsExternalLink": true,
	}
	ungoverned := len(scopes) == 0
	for field := range fields {
		if !governed[field] {
			ungoverned = true
		}
	}
	if ungoverned {
		scopes = append([]string{"feature_settings"}, scopes...)
	}

	return scopes
}

func tailscaleCreateKeyScopes(input map[string]any) []string {
	key, _ := input["key"].(map[string]any)
	keyType, _ := key["keyType"].(string)
	switch keyType {
	case "", "auth":
		return []string{"auth_keys"}
	case "client":
		return []string{"oauth_keys"}
	case "federated":
		return []string{"federated_keys"}
	default:
		return nil
	}
}

func tailscaleOAuthAppScopes(input map[string]any) []string {
	app, _ := input["app"].(map[string]any)
	if _, ok := app["allowedNodeAttributes"]; ok {
		return []string{"oauth_apps", "devices:posture_attributes"}
	}

	return []string{"oauth_apps"}
}

func tailscaleLogStreamingScopes(map[string]any) []string {
	return []string{"log_streaming"}
}

// tailscaleOperations mirrors the upstream operation definitions: request
// shape, scopes, and required inputs of every Tailscale action.
var tailscaleOperations = []tailscaleOperation{
	{name: "list_devices", method: http.MethodGet, path: "/tailnet/-/devices", requiredScopes: []string{"devices:core:read"}},
	{name: "get_device", method: http.MethodGet, path: "/device/{deviceId}", pathParameters: []string{"deviceId"}, requiredScopes: []string{"devices:core:read"}},
	{name: "list_device_routes", method: http.MethodGet, path: "/device/{deviceId}/routes", pathParameters: []string{"deviceId"}, requiredScopes: []string{"devices:routes:read"}},
	{name: "get_device_posture_attributes", method: http.MethodGet, path: "/device/{deviceId}/attributes", pathParameters: []string{"deviceId"}, requiredScopes: []string{"devices:posture_attributes:read"}},
	{
		name: "list_configuration_audit_logs", method: http.MethodGet, path: "/tailnet/-/logging/configuration",
		queryParameters: []tailscaleQueryParameter{
			{inputName: "start", parameterName: "start"},
			{inputName: "end", parameterName: "end"},
			{inputName: "actors", parameterName: "actor", repeated: true},
			{inputName: "targets", parameterName: "target", repeated: true},
			{inputName: "events", parameterName: "event", repeated: true},
		},
		requiredScopes: []string{"logs:configuration:read"},
		requiredInputs: []tailscaleInputRequirement{
			{name: "start", kind: tailscaleInputString},
			{name: "end", kind: tailscaleInputString},
		},
	},
	{
		name: "get_log_streaming_status", method: http.MethodGet, path: "/tailnet/-/logging/{logType}/stream/status",
		pathParameters: []string{"logType"}, requiredScopes: []string{"log_streaming:read"},
		enums: map[string][]string{"logType": {"configuration", "network"}},
	},
	{name: "list_dns_nameservers", method: http.MethodGet, path: "/tailnet/-/dns/nameservers", requiredScopes: []string{"dns:read"}},
	{name: "get_dns_preferences", method: http.MethodGet, path: "/tailnet/-/dns/preferences", requiredScopes: []string{"dns:read"}},
	{name: "list_dns_search_paths", method: http.MethodGet, path: "/tailnet/-/dns/searchpaths", requiredScopes: []string{"dns:read"}},
	{name: "get_split_dns", method: http.MethodGet, path: "/tailnet/-/dns/split-dns", requiredScopes: []string{"dns:read"}},
	{name: "get_dns_configuration", method: http.MethodGet, path: "/tailnet/-/dns/configuration", requiredScopes: []string{"dns:read"}},
	{
		name: "list_users", method: http.MethodGet, path: "/tailnet/-/users",
		queryParameters: []tailscaleQueryParameter{
			{inputName: "type", parameterName: "type", defaultValue: "all"},
			{inputName: "role", parameterName: "role"},
		},
		requiredScopes: []string{"users:read"},
		enums: map[string][]string{
			"type": {"member", "shared", "all"},
			"role": {"owner", "member", "admin", "it-admin", "network-admin", "billing-admin", "auditor", "all"},
		},
	},
	{name: "get_user", method: http.MethodGet, path: "/users/{userId}", pathParameters: []string{"userId"}, requiredScopes: []string{"users:read"}},
	{name: "get_contacts", method: http.MethodGet, path: "/tailnet/-/contacts", requiredScopes: []string{"account_settings:read"}},
	{
		name: "get_tailnet_settings", method: http.MethodGet, path: "/tailnet/-/settings",
		requiredScopes: []string{"feature_settings:read", "logs:network:read", "networking_settings:read", "policy_file:read"},
		resolveScopes:  tailscaleOmitScope,
	},
	{name: "list_services", method: http.MethodGet, path: "/tailnet/-/services", requiredScopes: []string{"services:read"}},
	{name: "get_service", method: http.MethodGet, path: "/tailnet/-/services/{serviceName}", pathParameters: []string{"serviceName"}, requiredScopes: []string{"services:read"}},
	{
		name: "set_device_routes", method: http.MethodPost, path: "/device/{deviceId}/routes",
		pathParameters: []string{"deviceId"}, bodyFields: []string{"routes"}, requiredScopes: []string{"devices:routes"},
		requiredInputs: []tailscaleInputRequirement{{name: "routes", kind: tailscaleInputArray}},
	},
	{
		name: "set_device_authorized", method: http.MethodPost, path: "/device/{deviceId}/authorized",
		pathParameters: []string{"deviceId"}, bodyFields: []string{"authorized"}, requiredScopes: []string{"devices:core"},
		requiredInputs: []tailscaleInputRequirement{{name: "authorized", kind: tailscaleInputBoolean}},
	},
	{
		name: "set_device_name", method: http.MethodPost, path: "/device/{deviceId}/name",
		pathParameters: []string{"deviceId"}, bodyFields: []string{"name"}, requiredScopes: []string{"devices:core"},
		requiredInputs: []tailscaleInputRequirement{{name: "name", kind: tailscaleInputText}},
	},
	{
		name: "set_device_tags", method: http.MethodPost, path: "/device/{deviceId}/tags",
		pathParameters: []string{"deviceId"}, bodyFields: []string{"tags"}, requiredScopes: []string{"devices:core"},
		requiredInputs: []tailscaleInputRequirement{{name: "tags", kind: tailscaleInputArray}},
	},
	{
		name: "set_device_ip", method: http.MethodPost, path: "/device/{deviceId}/ip",
		pathParameters: []string{"deviceId"}, bodyFields: []string{"ipv4"}, requiredScopes: []string{"devices:core"},
		requiredInputs: []tailscaleInputRequirement{{name: "ipv4", kind: tailscaleInputString}},
	},
	{
		name: "set_device_posture_attribute", method: http.MethodPost, path: "/device/{deviceId}/attributes/{attributeKey}",
		pathParameters: []string{"deviceId", "attributeKey"}, bodyFields: []string{"value", "expiry", "comment"},
		requiredScopes: []string{"devices:posture_attributes"},
		requiredInputs: []tailscaleInputRequirement{{name: "value", kind: tailscaleInputScalar}},
	},
	{
		name: "set_dns_nameservers", method: http.MethodPost, path: "/tailnet/-/dns/nameservers",
		bodyFields: []string{"dns"}, requiredScopes: []string{"dns"},
		requiredInputs: []tailscaleInputRequirement{{name: "dns", kind: tailscaleInputArray}},
	},
	{
		name: "set_dns_preferences", method: http.MethodPost, path: "/tailnet/-/dns/preferences",
		bodyFields: []string{"magicDNS"}, requiredScopes: []string{"dns"},
		requiredInputs: []tailscaleInputRequirement{{name: "magicDNS", kind: tailscaleInputBoolean}},
	},
	{
		name: "set_dns_search_paths", method: http.MethodPost, path: "/tailnet/-/dns/searchpaths",
		bodyFields: []string{"searchPaths"}, requiredScopes: []string{"dns"},
		requiredInputs: []tailscaleInputRequirement{{name: "searchPaths", kind: tailscaleInputArray}},
	},
	{
		name: "update_split_dns", method: http.MethodPatch, path: "/tailnet/-/dns/split-dns",
		bodyInputName: "splitDns", requiredScopes: []string{"dns"},
		requiredInputs: []tailscaleInputRequirement{{name: "splitDns", kind: tailscaleInputObject}},
	},
	{
		name: "set_split_dns", method: http.MethodPut, path: "/tailnet/-/dns/split-dns",
		bodyInputName: "splitDns", requiredScopes: []string{"dns"},
		requiredInputs: []tailscaleInputRequirement{{name: "splitDns", kind: tailscaleInputObject}},
	},
	{
		name: "set_dns_configuration", method: http.MethodPost, path: "/tailnet/-/dns/configuration",
		bodyInputName: "configuration", requiredScopes: []string{"dns"},
		requiredInputs: []tailscaleInputRequirement{{name: "configuration", kind: tailscaleInputObject}},
	},
	{
		name: "update_tailnet_settings", method: http.MethodPatch, path: "/tailnet/-/settings",
		bodyInputName: "settings", requiredScopes: []string{"feature_settings", "logs:network", "networking_settings", "policy_file"},
		resolveScopes:  tailscaleSettingsScopes,
		requiredInputs: []tailscaleInputRequirement{{name: "settings", kind: tailscaleInputObject}},
	},
	{
		name: "update_service", method: http.MethodPut, path: "/tailnet/-/services/{serviceName}",
		pathParameters: []string{"serviceName"}, bodyInputName: "service", requiredScopes: []string{"services"},
		requiredInputs: []tailscaleInputRequirement{{name: "service", kind: tailscaleInputObject}},
	},
	{name: "list_service_hosts", method: http.MethodGet, path: "/tailnet/-/services/{serviceName}/devices", pathParameters: []string{"serviceName"}, requiredScopes: []string{"services", "devices:core"}},
	{name: "get_service_device_approval", method: http.MethodGet, path: "/tailnet/-/services/{serviceName}/device/{deviceId}/approved", pathParameters: []string{"serviceName", "deviceId"}, requiredScopes: []string{"services", "devices:core"}},
	{
		name: "update_service_device_approval", method: http.MethodPost, path: "/tailnet/-/services/{serviceName}/device/{deviceId}/approved",
		pathParameters: []string{"serviceName", "deviceId"}, bodyFields: []string{"approved"},
		requiredScopes: []string{"services", "devices:core"},
		requiredInputs: []tailscaleInputRequirement{{name: "approved", kind: tailscaleInputBoolean}},
	},
	{
		name: "batch_update_device_posture_attributes", method: http.MethodPatch, path: "/tailnet/-/device-attributes",
		bodyFields: []string{"nodes", "comment"}, requiredScopes: []string{"devices:posture_attributes"},
		requiredInputs: []tailscaleInputRequirement{{name: "nodes", kind: tailscaleInputObject}},
	},
	{name: "delete_device", method: http.MethodDelete, path: "/device/{deviceId}", pathParameters: []string{"deviceId"}, requiredScopes: []string{"devices:core"}},
	{name: "expire_device_key", method: http.MethodPost, path: "/device/{deviceId}/expire", pathParameters: []string{"deviceId"}, requiredScopes: []string{"devices:core"}},
	{
		name: "set_device_key_expiry", method: http.MethodPost, path: "/device/{deviceId}/key",
		pathParameters: []string{"deviceId"}, bodyFields: []string{"keyExpiryDisabled"}, requiredScopes: []string{"devices:core"},
		requiredInputs: []tailscaleInputRequirement{{name: "keyExpiryDisabled", kind: tailscaleInputBoolean}},
	},
	{name: "delete_device_posture_attribute", method: http.MethodDelete, path: "/device/{deviceId}/attributes/{attributeKey}", pathParameters: []string{"deviceId", "attributeKey"}, requiredScopes: []string{"devices:posture_attributes"}},
	{
		name: "get_log_streaming_configuration", method: http.MethodGet, path: "/tailnet/-/logging/{logType}/stream",
		pathParameters: []string{"logType"}, requiredScopes: []string{"log_streaming:read"},
		enums: map[string][]string{"logType": {"configuration", "network"}},
	},
	{
		name: "set_log_streaming_configuration", method: http.MethodPut, path: "/tailnet/-/logging/{logType}/stream",
		pathParameters: []string{"logType"}, bodyInputName: "configuration",
		requiredScopes: []string{"log_streaming", "device_invites", "policy_file"},
		resolveScopes:  tailscaleLogStreamingScopes,
		requiredInputs: []tailscaleInputRequirement{{name: "configuration", kind: tailscaleInputObject}},
		enums:          map[string][]string{"logType": {"configuration", "network"}},
	},
	{
		name: "disable_log_streaming", method: http.MethodDelete, path: "/tailnet/-/logging/{logType}/stream",
		pathParameters: []string{"logType"}, requiredScopes: []string{"log_streaming"},
		enums: map[string][]string{"logType": {"configuration", "network"}},
	},
	{
		name: "get_aws_external_id", method: http.MethodPost, path: "/tailnet/-/aws-external-id",
		bodyFields: []string{"reusable"}, requiredScopes: []string{"log_streaming"},
	},
	{
		name: "validate_aws_external_id", method: http.MethodPost, path: "/tailnet/-/aws-external-id/{externalId}/validate-aws-trust-policy",
		pathParameters: []string{"externalId"}, bodyFields: []string{"roleArn"}, requiredScopes: []string{"log_streaming"},
		requiredInputs: []tailscaleInputRequirement{{name: "roleArn", kind: tailscaleInputString}},
	},
	{
		name: "list_keys", method: http.MethodGet, path: "/tailnet/-/keys",
		queryParameters: []tailscaleQueryParameter{{inputName: "all", parameterName: "all"}},
		requiredScopes:  []string{"api_access_tokens:read", "auth_keys:read", "oauth_keys:read", "federated_keys:read"},
		resolveScopes:   tailscaleOmitScope,
	},
	{
		name: "create_key", method: http.MethodPost, path: "/tailnet/-/keys",
		bodyInputName: "key", requiredScopes: []string{"auth_keys", "oauth_keys", "federated_keys"},
		resolveScopes:  tailscaleCreateKeyScopes,
		requiredInputs: []tailscaleInputRequirement{{name: "key", kind: tailscaleInputObject}},
	},
	{
		name: "get_key", method: http.MethodGet, path: "/tailnet/-/keys/{keyId}", pathParameters: []string{"keyId"},
		requiredScopes: []string{"api_access_tokens:read", "auth_keys:read", "oauth_keys:read", "federated_keys:read"},
		resolveScopes:  tailscaleOmitScope,
	},
	{
		name: "delete_key", method: http.MethodDelete, path: "/tailnet/-/keys/{keyId}", pathParameters: []string{"keyId"},
		requiredScopes: []string{"api_access_tokens", "auth_keys", "oauth_keys", "federated_keys"},
		resolveScopes:  tailscaleOmitScope,
	},
	{
		name: "update_key", method: http.MethodPut, path: "/tailnet/-/keys/{keyId}",
		pathParameters: []string{"keyId"}, bodyInputName: "key", requiredScopes: []string{"oauth_keys", "federated_keys"},
		resolveScopes:  tailscaleOmitScope,
		requiredInputs: []tailscaleInputRequirement{{name: "key", kind: tailscaleInputObject}},
	},
	{
		name: "get_policy_file", method: http.MethodGet, path: "/tailnet/-/acl",
		queryParameters:  []tailscaleQueryParameter{{inputName: "details", parameterName: "details"}},
		responseEnvelope: &tailscaleResponseEnvelope{bodyField: "policy", headers: map[string]string{"etag": "etag"}},
		requiredScopes:   []string{"policy_file:read"},
	},
	{
		name: "set_policy_file", method: http.MethodPost, path: "/tailnet/-/acl",
		bodyInputName: "policy", headerFields: map[string]string{"ifMatch": "If-Match"}, requiredScopes: []string{"policy_file"},
		requiredInputs: []tailscaleInputRequirement{{name: "policy", kind: tailscaleInputObject}},
	},
	{
		name: "update_user_role", method: http.MethodPost, path: "/users/{userId}/role",
		pathParameters: []string{"userId"}, bodyFields: []string{"role"}, requiredScopes: []string{"users"},
		requiredInputs: []tailscaleInputRequirement{{name: "role", kind: tailscaleInputString}},
	},
	{name: "approve_user", method: http.MethodPost, path: "/users/{userId}/approve", pathParameters: []string{"userId"}, requiredScopes: []string{"users"}},
	{name: "suspend_user", method: http.MethodPost, path: "/users/{userId}/suspend", pathParameters: []string{"userId"}, requiredScopes: []string{"users"}},
	{name: "restore_user", method: http.MethodPost, path: "/users/{userId}/restore", pathParameters: []string{"userId"}, requiredScopes: []string{"users"}},
	{name: "delete_user", method: http.MethodPost, path: "/users/{userId}/delete", pathParameters: []string{"userId"}, requiredScopes: []string{"users"}},
	{
		name: "update_contact", method: http.MethodPatch, path: "/tailnet/-/contacts/{contactType}",
		pathParameters: []string{"contactType"}, bodyFields: []string{"email"}, requiredScopes: []string{"account_settings"},
		requiredInputs: []tailscaleInputRequirement{{name: "email", kind: tailscaleInputString}},
		enums:          map[string][]string{"contactType": {"account", "support", "security"}},
	},
	{
		name: "resend_contact_verification_email", method: http.MethodPost, path: "/tailnet/-/contacts/{contactType}/resend-verification-email",
		pathParameters: []string{"contactType"}, requiredScopes: []string{"account_settings"},
		enums: map[string][]string{"contactType": {"account", "support", "security"}},
	},
	{name: "list_webhooks", method: http.MethodGet, path: "/tailnet/-/webhooks", requiredScopes: []string{"webhooks:read"}},
	{
		name: "create_webhook", method: http.MethodPost, path: "/tailnet/-/webhooks",
		bodyInputName: "webhook", requiredScopes: []string{"webhooks"},
		requiredInputs: []tailscaleInputRequirement{{name: "webhook", kind: tailscaleInputObject}},
	},
	{name: "get_webhook", method: http.MethodGet, path: "/webhooks/{endpointId}", pathParameters: []string{"endpointId"}, requiredScopes: []string{"webhooks:read"}},
	{
		name: "update_webhook", method: http.MethodPatch, path: "/webhooks/{endpointId}",
		pathParameters: []string{"endpointId"}, bodyInputName: "webhook", requiredScopes: []string{"webhooks"},
		requiredInputs: []tailscaleInputRequirement{{name: "webhook", kind: tailscaleInputObject}},
	},
	{name: "delete_webhook", method: http.MethodDelete, path: "/webhooks/{endpointId}", pathParameters: []string{"endpointId"}, requiredScopes: []string{"webhooks"}},
	{name: "test_webhook", method: http.MethodPost, path: "/webhooks/{endpointId}/test", pathParameters: []string{"endpointId"}, requiredScopes: []string{"webhooks"}},
	{name: "rotate_webhook_secret", method: http.MethodPost, path: "/webhooks/{endpointId}/rotate", pathParameters: []string{"endpointId"}, requiredScopes: []string{"webhooks"}},
	{name: "delete_service", method: http.MethodDelete, path: "/tailnet/-/services/{serviceName}", pathParameters: []string{"serviceName"}, requiredScopes: []string{"services"}},
	{name: "list_oauth_apps", method: http.MethodGet, path: "/tailnet/-/oauth-apps", requiredScopes: []string{"oauth_apps:read"}},
	{
		name: "create_oauth_app", method: http.MethodPost, path: "/tailnet/-/oauth-apps",
		bodyInputName: "app", requiredScopes: []string{"oauth_apps", "devices:posture_attributes"},
		resolveScopes:  tailscaleOAuthAppScopes,
		requiredInputs: []tailscaleInputRequirement{{name: "app", kind: tailscaleInputObject}},
	},
	{name: "get_oauth_app", method: http.MethodGet, path: "/tailnet/-/oauth-apps/{appId}", pathParameters: []string{"appId"}, requiredScopes: []string{"oauth_apps:read"}},
	{
		name: "update_oauth_app", method: http.MethodPut, path: "/tailnet/-/oauth-apps/{appId}",
		pathParameters: []string{"appId"}, bodyInputName: "app", requiredScopes: []string{"oauth_apps", "devices:posture_attributes"},
		resolveScopes:  func(map[string]any) []string { return []string{"oauth_apps"} },
		requiredInputs: []tailscaleInputRequirement{{name: "app", kind: tailscaleInputObject}},
	},
	{name: "delete_oauth_app", method: http.MethodDelete, path: "/tailnet/-/oauth-apps/{appId}", pathParameters: []string{"appId"}, requiredScopes: []string{"oauth_apps"}},
	{name: "list_device_invites", method: http.MethodGet, path: "/device/{deviceId}/device-invites", pathParameters: []string{"deviceId"}, requiredScopes: []string{"device_invites:read"}},
	{name: "get_device_invite", method: http.MethodGet, path: "/device-invites/{deviceInviteId}", pathParameters: []string{"deviceInviteId"}, requiredScopes: []string{"device_invites:read"}},
	{name: "delete_device_invite", method: http.MethodDelete, path: "/device-invites/{deviceInviteId}", pathParameters: []string{"deviceInviteId"}, requiredScopes: []string{"device_invites"}},
	{
		name: "list_network_flow_logs", method: http.MethodGet, path: "/tailnet/-/logging/network",
		queryParameters: []tailscaleQueryParameter{
			{inputName: "start", parameterName: "start"},
			{inputName: "end", parameterName: "end"},
		},
		requiredScopes: []string{"logs:network:read"},
		requiredInputs: []tailscaleInputRequirement{
			{name: "start", kind: tailscaleInputString},
			{name: "end", kind: tailscaleInputString},
		},
	},
	{
		name: "preview_policy_rule_matches", method: http.MethodPost, path: "/tailnet/-/acl/preview",
		queryParameters: []tailscaleQueryParameter{
			{inputName: "type", parameterName: "type"},
			{inputName: "previewFor", parameterName: "previewFor"},
		},
		bodyInputName: "policy", requiredScopes: []string{"policy_file:read"},
		requiredInputs: []tailscaleInputRequirement{
			{name: "type", kind: tailscaleInputString},
			{name: "previewFor", kind: tailscaleInputString},
			{name: "policy", kind: tailscaleInputObject},
		},
		enums: map[string][]string{"type": {"user", "ipport"}},
	},
	{
		name: "validate_policy_file", method: http.MethodPost, path: "/tailnet/-/acl/validate",
		bodyInputName: "validation", requiredScopes: []string{"policy_file:read"},
		requiredInputs: []tailscaleInputRequirement{{name: "validation", kind: tailscaleInputAny}},
	},
	{name: "list_posture_integrations", method: http.MethodGet, path: "/tailnet/-/posture/integrations", requiredScopes: []string{"feature_settings:read"}},
	{
		name: "create_posture_integration", method: http.MethodPost, path: "/tailnet/-/posture/integrations",
		bodyInputName: "integration", requiredScopes: []string{"feature_settings"},
		requiredInputs: []tailscaleInputRequirement{{name: "integration", kind: tailscaleInputObject}},
	},
	{name: "get_posture_integration", method: http.MethodGet, path: "/posture/integrations/{integrationId}", pathParameters: []string{"integrationId"}, requiredScopes: []string{"feature_settings:read"}},
	{
		name: "update_posture_integration", method: http.MethodPatch, path: "/posture/integrations/{integrationId}",
		pathParameters: []string{"integrationId"}, bodyInputName: "integration", requiredScopes: []string{"feature_settings"},
		requiredInputs: []tailscaleInputRequirement{{name: "integration", kind: tailscaleInputObject}},
	},
	{name: "delete_posture_integration", method: http.MethodDelete, path: "/posture/integrations/{integrationId}", pathParameters: []string{"integrationId"}, requiredScopes: []string{"feature_settings"}},
}
