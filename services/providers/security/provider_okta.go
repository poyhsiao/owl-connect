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

var oktaLifecycleOperations = map[string]bool{
	"activate": true, "reactivate": true, "deactivate": true, "suspend": true,
	"unsuspend": true, "unlock": true, "expire_password": true,
}

type oktaCredential struct {
	OrgURL   string `json:"orgUrl"`
	APIToken string `json:"apiToken"`
}

type oktaAuth struct {
	orgURL        string
	authorization string
}

// oktaExecutor implements the Okta user, group, and membership actions, the
// /users/me identity query, and the Okta proxy.
type oktaExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewOktaExecutor() *oktaExecutor {
	return &oktaExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *oktaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := e.readAuthority(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "okta.list_users":
		query := url.Values{}
		oktaSetQuery(query, "limit", oktaOptionalInt(req.Input["limit"], 200))
		for field, name := range map[string]string{"after": "after", "search": "search", "filter": "filter", "q": "q", "sortBy": "sortBy", "fields": "fields"} {
			oktaSetQuery(query, name, req.Input[field])
		}
		if order := oktaOptionalString(req.Input["sortOrder"]); order != "" {
			query.Set("sortOrder", order)
		} else {
			query.Set("sortOrder", "asc")
		}
		payload, header, err := e.request(ctx, auth, http.MethodGet, "/api/v1/users", query, nil, false)
		if err != nil {
			return nil, err
		}
		raw, err := oktaResponseObjectArray(payload, "users")
		if err != nil {
			return nil, err
		}
		users := make([]any, 0, len(raw))
		for _, record := range raw {
			users = append(users, oktaUser(record))
		}
		return map[string]any{"users": users, "nextAfter": oktaNextAfter(header), "raw": raw}, nil
	case "okta.get_user":
		userID, err := oktaRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		raw, _, err := e.requestObject(ctx, auth, "/api/v1/users/"+url.PathEscape(userID), "user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": oktaUser(raw), "raw": raw}, nil
	case "okta.create_user":
		profile, err := oktaRequiredRecord(req.Input["profile"], "profile")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"profile": profile}
		if credentials, ok := req.Input["credentials"].(map[string]any); ok {
			body["credentials"] = credentials
		}
		if rawGroupIDs, ok := req.Input["groupIds"].([]any); ok {
			groupIDs := make([]any, 0, len(rawGroupIDs))
			for index, item := range rawGroupIDs {
				groupID, err := oktaRequiredString(item, "groupIds["+strconv.Itoa(index)+"]")
				if err != nil {
					return nil, err
				}
				groupIDs = append(groupIDs, groupID)
			}
			body["groupIds"] = groupIDs
		}
		query := url.Values{}
		activate := true
		if flag, ok := req.Input["activate"].(bool); ok {
			activate = flag
		}
		query.Set("activate", strconv.FormatBool(activate))
		providerFlag := false
		if flag, ok := req.Input["provider"].(bool); ok {
			providerFlag = flag
		}
		query.Set("provider", strconv.FormatBool(providerFlag))
		oktaSetQuery(query, "nextLogin", req.Input["nextLogin"])
		payload, _, err := e.request(ctx, auth, http.MethodPost, "/api/v1/users", query, body, false)
		if err != nil {
			return nil, err
		}
		raw, err := oktaResponseObject(payload, "user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": oktaUser(raw), "raw": raw}, nil
	case "okta.update_user":
		userID, err := oktaRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if profile, ok := req.Input["profile"].(map[string]any); ok {
			body["profile"] = profile
		}
		if credentials, ok := req.Input["credentials"].(map[string]any); ok {
			body["credentials"] = credentials
		}
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "profile or credentials is required")
		}
		query := url.Values{}
		oktaSetQuery(query, "strict", req.Input["strict"])
		payload, _, err := e.request(ctx, auth, http.MethodPost, "/api/v1/users/"+url.PathEscape(userID), query, body, false)
		if err != nil {
			return nil, err
		}
		raw, err := oktaResponseObject(payload, "user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": oktaUser(raw), "raw": raw}, nil
	case "okta.delete_user":
		userID, err := oktaRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		current, _, err := e.requestObject(ctx, auth, "/api/v1/users/"+url.PathEscape(userID), "user")
		if err != nil {
			return nil, err
		}
		wasDeactivated, _ := current["status"].(string)
		query := url.Values{}
		oktaSetQuery(query, "sendEmail", req.Input["sendEmail"])
		if _, _, err := e.request(ctx, auth, http.MethodDelete, "/api/v1/users/"+url.PathEscape(userID), query, nil, false); err != nil {
			return nil, err
		}
		result := "deactivated"
		if wasDeactivated == "DEPROVISIONED" {
			result = "deleted"
		}
		return map[string]any{"userId": userID, "result": result, "deleted": wasDeactivated == "DEPROVISIONED"}, nil
	case "okta.lifecycle_user":
		userID, err := oktaRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		operation, err := oktaLifecycleOperation(req.Input["operation"])
		if err != nil {
			return nil, err
		}
		useTemporaryPassword := operation == "expire_password" && req.Input["tempPassword"] == true
		pathOperation := operation
		if useTemporaryPassword {
			pathOperation = "expire_password_with_temp_password"
		}
		query := url.Values{}
		if useTemporaryPassword {
			oktaSetQuery(query, "revokeSessions", req.Input["revokeSessions"])
		} else if operation == "activate" || operation == "reactivate" || operation == "deactivate" {
			oktaSetQuery(query, "sendEmail", req.Input["sendEmail"])
		}
		payload, _, err := e.request(ctx, auth, http.MethodPost, "/api/v1/users/"+url.PathEscape(userID)+"/lifecycle/"+pathOperation, query, nil, false)
		if err != nil {
			return nil, err
		}
		var result any
		if payload != nil {
			result, err = oktaResponseObject(payload, "lifecycle response")
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"userId": userID, "operation": operation, "result": result, "raw": result}, nil
	case "okta.list_groups":
		query := url.Values{}
		oktaSetQuery(query, "limit", req.Input["limit"])
		for field, name := range map[string]string{"after": "after", "search": "search", "filter": "filter", "q": "q", "expand": "expand", "sortBy": "sortBy"} {
			oktaSetQuery(query, name, req.Input[field])
		}
		if order := oktaOptionalString(req.Input["sortOrder"]); order != "" {
			query.Set("sortOrder", order)
		} else {
			query.Set("sortOrder", "asc")
		}
		payload, header, err := e.request(ctx, auth, http.MethodGet, "/api/v1/groups", query, nil, false)
		if err != nil {
			return nil, err
		}
		raw, err := oktaResponseObjectArray(payload, "groups")
		if err != nil {
			return nil, err
		}
		groups := make([]any, 0, len(raw))
		for _, record := range raw {
			groups = append(groups, oktaGroup(record))
		}
		return map[string]any{"groups": groups, "nextAfter": oktaNextAfter(header), "raw": raw}, nil
	case "okta.get_group":
		groupID, err := oktaRequiredString(req.Input["groupId"], "groupId")
		if err != nil {
			return nil, err
		}
		raw, _, err := e.requestObject(ctx, auth, "/api/v1/groups/"+url.PathEscape(groupID), "group")
		if err != nil {
			return nil, err
		}
		return map[string]any{"group": oktaGroup(raw), "raw": raw}, nil
	case "okta.create_group", "okta.update_group":
		groupID := ""
		if req.ActionID == "okta.update_group" {
			groupID, err = oktaRequiredString(req.Input["groupId"], "groupId")
			if err != nil {
				return nil, err
			}
		}
		profile, err := oktaInputGroupProfile(req.Input["profile"])
		if err != nil {
			return nil, err
		}
		method := http.MethodPost
		path := "/api/v1/groups"
		if groupID != "" {
			method = http.MethodPut
			path += "/" + url.PathEscape(groupID)
		}
		payload, _, err := e.request(ctx, auth, method, path, nil, map[string]any{"profile": profile}, false)
		if err != nil {
			return nil, err
		}
		raw, err := oktaResponseObject(payload, "group")
		if err != nil {
			return nil, err
		}
		return map[string]any{"group": oktaGroup(raw), "raw": raw}, nil
	case "okta.delete_group":
		groupID, err := oktaRequiredString(req.Input["groupId"], "groupId")
		if err != nil {
			return nil, err
		}
		if _, _, err := e.request(ctx, auth, http.MethodDelete, "/api/v1/groups/"+url.PathEscape(groupID), nil, nil, false); err != nil {
			return nil, err
		}
		return map[string]any{"groupId": groupID, "deleted": true}, nil
	case "okta.list_group_users":
		groupID, err := oktaRequiredString(req.Input["groupId"], "groupId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		limit := 1000
		if value, ok := req.Input["limit"].(float64); ok {
			limit = int(value)
		}
		query.Set("limit", strconv.Itoa(limit))
		oktaSetQuery(query, "after", req.Input["after"])
		payload, header, err := e.request(ctx, auth, http.MethodGet, "/api/v1/groups/"+url.PathEscape(groupID)+"/users", query, nil, false)
		if err != nil {
			return nil, err
		}
		raw, err := oktaResponseObjectArray(payload, "users")
		if err != nil {
			return nil, err
		}
		users := make([]any, 0, len(raw))
		for _, record := range raw {
			users = append(users, oktaUser(record))
		}
		return map[string]any{"users": users, "nextAfter": oktaNextAfter(header), "raw": raw}, nil
	case "okta.add_user_to_group", "okta.remove_user_from_group":
		groupID, err := oktaRequiredString(req.Input["groupId"], "groupId")
		if err != nil {
			return nil, err
		}
		userID, err := oktaRequiredString(req.Input["userId"], "userId")
		if err != nil {
			return nil, err
		}
		method := http.MethodPut
		key := "added"
		if req.ActionID == "okta.remove_user_from_group" {
			method = http.MethodDelete
			key = "removed"
		}
		if _, _, err := e.request(ctx, auth, method, "/api/v1/groups/"+url.PathEscape(groupID)+"/users/"+url.PathEscape(userID), nil, nil, false); err != nil {
			return nil, err
		}
		return map[string]any{"groupId": groupID, "userId": userID, key: true}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads /users/me to prove the org URL and token work.
func (e *oktaExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, err := e.readAuthority(credential)
	if err != nil {
		return "", err
	}
	payload, _, err := e.request(ctx, auth, http.MethodGet, "/api/v1/users/me", nil, nil, true)
	if err != nil {
		return "", err
	}
	raw, err := oktaResponseObject(payload, "user")
	if err != nil {
		return "", err
	}
	user := oktaUser(raw)
	userID, _ := user["id"].(string)
	if userID == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Okta field user.id is missing")
	}
	host := ""
	if parsed, err := url.Parse(auth.orgURL); err == nil {
		host = parsed.Host
	}

	return "okta:" + host + ":" + userID, nil
}

func (e *oktaExecutor) readAuthority(credentials string) (oktaAuth, error) {
	if strings.TrimSpace(credentials) == "" {
		return oktaAuth{}, contract.Errorf(contract.ErrCredentialInvalid, "The Okta Connection credential is required.")
	}
	var credential oktaCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return oktaAuth{}, contract.Errorf(contract.ErrCredentialInvalid, "The Okta Connection credential must be a JSON object.")
	}
	orgURL, err := e.normalizeOrgURL(credential.OrgURL)
	if err != nil {
		return oktaAuth{}, err
	}
	apiToken := strings.TrimSpace(credential.APIToken)
	if apiToken == "" {
		return oktaAuth{}, contract.Errorf(contract.ErrCredentialInvalid, "apiToken is required")
	}

	return oktaAuth{orgURL: orgURL, authorization: "SSWS " + apiToken}, nil
}

// normalizeOrgURL accepts an org URL with or without a scheme and returns its
// https origin.
func (e *oktaExecutor) normalizeOrgURL(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "orgUrl is required")
	}
	candidate := raw
	if !strings.Contains(candidate, "://") {
		candidate = "https://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "orgUrl must be a valid URL")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "orgUrl must use https")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "orgUrl must not include credentials")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "orgUrl must not target a private address")
		}
	}

	return parsed.Scheme + "://" + parsed.Host, nil
}

func (e *oktaExecutor) request(ctx context.Context, auth oktaAuth, method, path string, query url.Values, body map[string]any, validate bool) (any, http.Header, error) {
	target := auth.orgURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "authorization": auth.authorization}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers, ResponseHeader: &header,
	})
	if err != nil {
		return nil, nil, err
	}
	var payload any
	text := strings.TrimSpace(string(raw))
	if text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Okta returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		return nil, header, oktaError(status, payload, validate)
	}

	return payload, header, nil
}

func (e *oktaExecutor) requestObject(ctx context.Context, auth oktaAuth, path, field string) (map[string]any, http.Header, error) {
	payload, header, err := e.request(ctx, auth, http.MethodGet, path, nil, nil, false)
	if err != nil {
		return nil, nil, err
	}
	record, err := oktaResponseObject(payload, field)

	return record, header, err
}

func oktaError(status int, payload any, validate bool) error {
	message := oktaErrorMessage(payload)
	if message == "" {
		message = "Okta request failed with HTTP " + strconv.Itoa(status)
	}
	if validate && (status == 400 || status == 401 || status == 403) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == 400 || status == 401 || status == 403 || status == 429 || status >= 500 {
		return providers.ProviderStatusError(status, message)
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func oktaErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, field := range []string{"errorSummary", "message"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func oktaRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	text = strings.TrimSpace(text)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return text, nil
}

func oktaRequiredRecord(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return record, nil
}

func oktaLifecycleOperation(value any) (string, error) {
	operation, err := oktaRequiredString(value, "operation")
	if err != nil {
		return "", err
	}
	if !oktaLifecycleOperations[operation] {
		return "", contract.Errorf(contract.ErrInvalidInput, "operation is not supported")
	}

	return operation, nil
}

func oktaInputGroupProfile(value any) (map[string]any, error) {
	profile, err := oktaRequiredRecord(value, "profile")
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(profile))
	for key, item := range profile {
		out[key] = item
	}
	name, err := oktaRequiredString(profile["name"], "profile.name")
	if err != nil {
		return nil, err
	}
	out["name"] = name

	return out, nil
}

func oktaResponseObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Okta returned invalid %s", field)
	}

	return record, nil
}

func oktaResponseObjectArray(value any, field string) ([]map[string]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Okta returned invalid %s", field)
	}
	out := make([]map[string]any, 0, len(array))
	for _, item := range array {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Okta returned invalid %s", field)
		}
		out = append(out, record)
	}

	return out, nil
}

func oktaResponseString(value any, field string) (string, error) {
	if text, ok := value.(string); ok && text != "" {
		return text, nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "Okta field %s is missing", field)
}

func oktaUser(raw map[string]any) map[string]any {
	id, _ := oktaResponseString(raw["id"], "user.id")
	profile, _ := raw["profile"].(map[string]any)
	if profile == nil {
		profile = map[string]any{}
	}

	return map[string]any{
		"id":              id,
		"status":          oktaNullableString(raw["status"]),
		"created":         oktaNullableString(raw["created"]),
		"activated":       oktaNullableString(raw["activated"]),
		"statusChanged":   oktaNullableString(raw["statusChanged"]),
		"lastLogin":       oktaNullableString(raw["lastLogin"]),
		"lastUpdated":     oktaNullableString(raw["lastUpdated"]),
		"passwordChanged": oktaNullableString(raw["passwordChanged"]),
		"profile":         profile,
		"raw":             raw,
	}
}

func oktaGroup(raw map[string]any) map[string]any {
	id, _ := oktaResponseString(raw["id"], "group.id")
	profile, _ := raw["profile"].(map[string]any)
	if profile == nil {
		profile = map[string]any{}
	}
	objectClass := []any{}
	if values, ok := raw["objectClass"].([]any); ok {
		for _, value := range values {
			if text, ok := value.(string); ok {
				objectClass = append(objectClass, text)
			}
		}
	}

	return map[string]any{
		"id":                    id,
		"type":                  oktaNullableString(raw["type"]),
		"created":               oktaNullableString(raw["created"]),
		"lastUpdated":           oktaNullableString(raw["lastUpdated"]),
		"lastMembershipUpdated": oktaNullableString(raw["lastMembershipUpdated"]),
		"objectClass":           objectClass,
		"profile":               profile,
		"raw":                   raw,
	}
}

func oktaNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func oktaNextAfter(header http.Header) any {
	link := header.Get("link")
	if link == "" {
		return nil
	}
	for _, part := range strings.Split(link, ",") {
		segments := strings.Split(part, ";")
		for index := range segments {
			segments[index] = strings.TrimSpace(segments[index])
		}
		relation := false
		for _, segment := range segments[1:] {
			if segment == "rel=next" || segment == `rel="next"` {
				relation = true
			}
		}
		target := segments[0]
		if !relation || !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
			continue
		}
		parsed, err := url.Parse(target[1 : len(target)-1])
		if err != nil {
			return nil
		}
		if after := parsed.Query().Get("after"); after != "" {
			return after
		}
		return nil
	}

	return nil
}

func oktaOptionalString(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

func oktaOptionalInt(value any, fallback int) any {
	if number, ok := value.(float64); ok {
		return int(number)
	}

	return fallback
}

func oktaSetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if typed != "" {
			query.Set(key, typed)
		}
	case float64:
		query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Set(key, strconv.Itoa(typed))
	case bool:
		query.Set(key, strconv.FormatBool(typed))
	}
}

// oktaProxy forwards caller requests to the Okta org with the SSWS token,
// reusing the bounded generic proxy.
type oktaProxy struct {
	executor *oktaExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewOktaProxy() *oktaProxy {
	return &oktaProxy{
		executor: NewOktaExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "SSWS " + apiKey
			},
		},
	}
}

func (p *oktaProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := p.executor.readAuthority(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": auth.orgURL,
		"apiKey":  strings.TrimPrefix(auth.authorization, "SSWS "),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Okta Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
