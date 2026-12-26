package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	launchDarklyAPIBaseURL = "https://app.launchdarkly.com/api/v2"
	launchDarklyAPIVersion = "20240415"
	launchDarklyJSON       = "application/json"
	launchDarklyPatch      = "application/json; domain-model=launchdarkly.semanticpatch"
	launchDarklyMerge      = "application/merge-patch+json"
)

// launchDarklyExecutor implements the LaunchDarkly API v2 actions.
type launchDarklyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLaunchDarklyExecutor() *launchDarklyExecutor {
	return &launchDarklyExecutor{client: http.DefaultClient, baseURL: launchDarklyAPIBaseURL}
}

func (e *launchDarklyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LaunchDarkly", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input

	var method, path, contentType string
	var body any
	query := url.Values{}
	keyErr := error(nil)

	required := func(field string) string {
		if keyErr != nil {
			return ""
		}
		var value string
		value, keyErr = providers.ProviderInputString(input, field)
		return providers.JSEncode(value)
	}

	switch req.ActionID {
	case "launch_darkly.get_caller_identity":
		path = "/caller-identity"

	case "launch_darkly.list_projects":
		path = "/projects"
		launchDarklyListQuery(query, input)
		launchDarklySet(query, "expand", input["expand"])
	case "launch_darkly.get_project":
		path = "/projects/" + required("projectKey")
		launchDarklySet(query, "expand", input["expand"])
	case "launch_darkly.create_project":
		keyErr = launchDarklyRequire(input, []string{"key", "name"})
		method, path, body = http.MethodPost, "/projects", launchDarklyBody(input, map[string]string{
			"key": "key", "name": "name", "description": "description",
			"includeInSnippetByDefault": "includeInSnippetByDefault", "tags": "tags",
			"defaultClientSideAvailability": "defaultClientSideAvailability",
		})
	case "launch_darkly.patch_project":
		keyErr = launchDarklyRequireArray(input, "patch")
		method, path, body = http.MethodPatch, "/projects/"+required("projectKey"), launchDarklyArray(input, "patch")
	case "launch_darkly.delete_project":
		method, path = http.MethodDelete, "/projects/"+required("projectKey")

	case "launch_darkly.get_environments":
		path = "/projects/" + required("projectKey") + "/environments"
	case "launch_darkly.get_environment":
		path = "/projects/" + required("projectKey") + "/environments/" + required("environmentKey")
	case "launch_darkly.create_environment":
		keyErr = launchDarklyRequire(input, []string{"key", "name"})
		method, path, body = http.MethodPost, "/projects/"+required("projectKey")+"/environments", launchDarklyBody(input, map[string]string{
			"key": "key", "name": "name", "color": "color", "defaultTtl": "defaultTtl",
			"secureMode": "secureMode", "defaultTrackEvents": "defaultTrackEvents",
			"confirmChanges": "confirmChanges", "requireComments": "requireComments",
			"tags": "tags", "approvalSettings": "approvalSettings", "defaults": "defaults",
		})
	case "launch_darkly.patch_environment":
		keyErr = launchDarklyRequireArray(input, "patch")
		method, path, body = http.MethodPatch, "/projects/"+required("projectKey")+"/environments/"+required("environmentKey"), launchDarklyArray(input, "patch")
	case "launch_darkly.delete_environment":
		method, path = http.MethodDelete, "/projects/"+required("projectKey")+"/environments/"+required("environmentKey")

	case "launch_darkly.get_feature_flags":
		path = "/flags/" + required("projectKey")
		launchDarklyListQuery(query, input)
		launchDarklySet(query, "summary", input["summary"])
		launchDarklySet(query, "env", input["env"])
		launchDarklySet(query, "tag", input["tag"])
		launchDarklySet(query, "archived", input["archived"])
	case "launch_darkly.get_feature_flag":
		path = "/flags/" + required("projectKey") + "/" + required("featureFlagKey")
		launchDarklySet(query, "env", input["env"])
		launchDarklySet(query, "summary", input["summary"])
	case "launch_darkly.create_feature_flag":
		keyErr = launchDarklyRequire(input, []string{"key", "name", "kind"})
		method, path, body = http.MethodPost, "/flags/"+required("projectKey"), launchDarklyBody(input, map[string]string{
			"key": "key", "name": "name", "kind": "kind", "description": "description",
			"temporary": "temporary", "tags": "tags", "clientSideAvailability": "clientSideAvailability",
			"variations": "variations", "defaults": "defaults",
		})
	case "launch_darkly.patch_feature_flag":
		method, path = http.MethodPatch, "/flags/"+required("projectKey")+"/"+required("featureFlagKey")
		launchDarklySet(query, "dryRun", input["dryRun"])
		launchDarklySet(query, "ignoreConflicts", input["ignoreConflicts"])
		body, contentType = launchDarklyPatchBody(input, map[string]string{"environmentKey": "environmentKey", "comment": "comment"})
	case "launch_darkly.delete_feature_flag":
		method, path = http.MethodDelete, "/flags/"+required("projectKey")+"/"+required("featureFlagKey")

	case "launch_darkly.get_segments":
		path = "/segments/" + required("projectKey") + "/" + required("environmentKey")
		launchDarklyListQuery(query, input)
	case "launch_darkly.get_segment":
		path = "/segments/" + required("projectKey") + "/" + required("environmentKey") + "/" + required("segmentKey")
	case "launch_darkly.create_segment":
		keyErr = launchDarklyRequire(input, []string{"key", "name"})
		method, path, body = http.MethodPost, "/segments/"+required("projectKey")+"/"+required("environmentKey"), launchDarklyBody(input, map[string]string{
			"key": "key", "name": "name", "description": "description", "tags": "tags",
			"included": "included", "excluded": "excluded", "rules": "rules",
			"unbounded": "unbounded", "unboundedContextKind": "unboundedContextKind",
		})
	case "launch_darkly.patch_segment":
		method, path = http.MethodPatch, "/segments/"+required("projectKey")+"/"+required("environmentKey")+"/"+required("segmentKey")
		body, contentType = launchDarklyPatchBody(input, nil)
	case "launch_darkly.delete_segment":
		method, path = http.MethodDelete, "/segments/"+required("projectKey")+"/"+required("environmentKey")+"/"+required("segmentKey")

	case "launch_darkly.search_contexts":
		method, path, body = http.MethodPost, "/projects/"+required("projectKey")+"/environments/"+required("environmentKey")+"/contexts/search", launchDarklyContextPage(input)
	case "launch_darkly.get_contexts":
		path = "/projects/" + required("projectKey") + "/environments/" + required("environmentKey") + "/contexts/" + required("kind") + "/" + required("key")
		launchDarklyContextQuery(query, input)
	case "launch_darkly.search_context_instances":
		method, path, body = http.MethodPost, "/projects/"+required("projectKey")+"/environments/"+required("environmentKey")+"/context-instances/search", launchDarklyContextPage(input)
	case "launch_darkly.get_context_instances":
		path = "/projects/" + required("projectKey") + "/environments/" + required("environmentKey") + "/context-instances/" + required("contextInstanceId")
		launchDarklyContextQuery(query, input)

	case "launch_darkly.get_members":
		path = "/members"
		launchDarklyListQuery(query, input)
		launchDarklySet(query, "expand", input["expand"])
	case "launch_darkly.get_member":
		path = "/members/" + required("memberId")
		launchDarklySet(query, "expand", input["expand"])

	case "launch_darkly.list_teams":
		path = "/teams"
		launchDarklyListQuery(query, input)
		launchDarklySet(query, "expand", input["expand"])
	case "launch_darkly.get_team":
		path = "/teams/" + required("teamKey")
		launchDarklySet(query, "expand", input["expand"])
	case "launch_darkly.create_team":
		keyErr = launchDarklyRequire(input, []string{"key", "name"})
		method, path, body = http.MethodPost, "/teams", launchDarklyBody(input, map[string]string{
			"key": "key", "name": "name", "description": "description",
			"customRoleKeys": "customRoleKeys", "memberIds": "memberIDs",
			"maintainerIds": "maintainerIds", "roleAttributes": "roleAttributes",
		})
	case "launch_darkly.patch_team":
		method, path, contentType = http.MethodPatch, "/teams/"+required("teamKey"), launchDarklyPatch
		launchDarklySet(query, "expand", input["expand"])
		instructions, arrErr := launchDarklyObjectArray(input["instructions"], "instructions")
		if arrErr != nil {
			keyErr = arrErr
		} else {
			body = launchDarklyCompact(map[string]any{"comment": input["comment"], "instructions": instructions})
		}
	case "launch_darkly.delete_team":
		method, path = http.MethodDelete, "/teams/"+required("teamKey")
	case "launch_darkly.add_member_to_teams":
		members, arrErr := launchDarklyStringArray(input["memberIds"], "memberIds")
		if arrErr != nil {
			keyErr = arrErr
		}
		teams, arrErr2 := launchDarklyStringArray(input["teamKeys"], "teamKeys")
		if keyErr == nil && arrErr2 != nil {
			keyErr = arrErr2
		}
		method, path, contentType = http.MethodPatch, "/teams", launchDarklyPatch
		body = launchDarklyCompact(map[string]any{
			"comment": input["comment"],
			"instructions": []any{map[string]any{
				"kind": "addMembersToTeams", "memberIDs": members, "teamKeys": teams,
			}},
		})

	case "launch_darkly.get_tags":
		path = "/tags"
		launchDarklySet(query, "limit", input["limit"])
		launchDarklySet(query, "offset", input["offset"])
		launchDarklySet(query, "pre", input["pre"])
		switch kind := input["kind"].(type) {
		case string:
			launchDarklySet(query, "kind", kind)
		default:
			if items, ok := kind.([]any); ok {
				for _, item := range items {
					if text := providers.ProviderStringValue(item); text != "" {
						query.Add("kind", text)
					}
				}
			}
		}

	case "launch_darkly.get_tokens":
		path = "/tokens"
		launchDarklySet(query, "limit", input["limit"])
		launchDarklySet(query, "offset", input["offset"])
		launchDarklySet(query, "showAll", input["showAll"])
	case "launch_darkly.get_token":
		path = "/tokens/" + required("tokenId")
	case "launch_darkly.create_token":
		keyErr = launchDarklyRequire(input, []string{"name"})
		method, path, body = http.MethodPost, "/tokens", launchDarklyBody(input, map[string]string{
			"name": "name", "description": "description", "role": "role",
			"customRoleIds": "customRoleIds", "inlineRole": "inlineRole",
			"serviceToken": "serviceToken", "defaultApiVersion": "defaultApiVersion",
		})
	case "launch_darkly.patch_token":
		keyErr = launchDarklyRequireArray(input, "patch")
		method, path, body = http.MethodPatch, "/tokens/"+required("tokenId"), launchDarklyArray(input, "patch")
	case "launch_darkly.delete_token":
		method, path = http.MethodDelete, "/tokens/"+required("tokenId")
	case "launch_darkly.reset_token":
		method, path = http.MethodPost, "/tokens/"+required("tokenId")+"/reset"
		launchDarklySet(query, "expiry", input["expiry"])

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if keyErr != nil {
		return nil, keyErr
	}
	if method == "" {
		method = http.MethodGet
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName:  auth.HeaderValue,
		"LD-API-Version": launchDarklyAPIVersion,
	}
	if contentType != "" && body != nil {
		headers["content-type"] = contentType
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, launchDarklyError(raw, status, secret)
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return value, nil
}

func launchDarklyError(raw []byte, status int, secret string) error {
	message := launchDarklyErrorMessage(raw)
	if message == "" {
		message = fmt.Sprintf("LaunchDarkly request failed with HTTP %d.", status)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func launchDarklyErrorMessage(raw []byte) string {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if items, ok := object["errors"].([]any); ok {
		var messages []string
		for _, item := range items {
			if entry, ok := item.(map[string]any); ok {
				for _, key := range []string{"message", "error"} {
					if text, ok := entry[key].(string); ok && strings.TrimSpace(text) != "" {
						messages = append(messages, strings.TrimSpace(text))
						break
					}
				}
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	return ""
}

func launchDarklyListQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"limit", "offset", "filter", "sort"} {
		launchDarklySet(query, key, input[key])
	}
}

func launchDarklyContextQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"filter", "sort", "limit", "continuationToken"} {
		launchDarklySet(query, key, input[key])
	}
}

func launchDarklyContextPage(input map[string]any) map[string]any {
	return launchDarklyCompact(map[string]any{
		"filter": input["filter"], "sort": input["sort"],
		"limit": input["limit"], "continuationToken": input["continuationToken"],
	})
}

func launchDarklySet(query url.Values, key string, value any) {
	if providers.ProviderStringValue(value) == "" && !launchDarklyBoolOrNumber(value) {
		return
	}
	query.Set(key, providers.ProviderStringValue(value))
}

func launchDarklyBoolOrNumber(value any) bool {
	switch value.(type) {
	case bool, float64, int:
		return true
	default:
		return false
	}
}

func launchDarklyCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func launchDarklyRequire(input map[string]any, fields []string) error {
	if override, ok := input["body"].(map[string]any); ok {
		for _, key := range fields {
			if _, exists := override[key]; !exists {
				return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		}
		return nil
	}
	for _, key := range fields {
		if value, ok := input[key].(string); !ok || strings.TrimSpace(value) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
	}
	return nil
}

func launchDarklyRequireArray(input map[string]any, key string) error {
	_, err := launchDarklyObjectArray(input[key], key)
	return err
}

func launchDarklyBody(input map[string]any, fields map[string]string) any {
	if override, ok := input["body"].(map[string]any); ok {
		return override
	}
	out := map[string]any{}
	for inputKey, bodyKey := range fields {
		if value, ok := input[inputKey]; ok {
			out[bodyKey] = value
		}
	}
	return launchDarklyCompact(out)
}

func launchDarklyArray(input map[string]any, key string) any {
	items, _ := launchDarklyObjectArray(input[key], key)
	return items
}

func launchDarklyObjectArray(value any, label string) ([]any, error) {
	if value == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", label)
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", label)
		}
	}
	return items, nil
}

func launchDarklyStringArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", label)
	}
	for _, item := range items {
		if _, ok := item.(string); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", label)
		}
	}
	return items, nil
}

func launchDarklyPatchBody(input map[string]any, extra map[string]string) (any, string) {
	if instructions, ok := input["instructions"].([]any); ok && len(instructions) > 0 {
		body := launchDarklyCompact(map[string]any{"instructions": instructions})
		for inputKey, bodyKey := range extra {
			if value, ok := input[inputKey]; ok {
				body[bodyKey] = value
			}
		}
		return launchDarklyCompact(body), launchDarklyPatch
	}
	if merge, ok := input["merge"].(map[string]any); ok {
		return merge, launchDarklyMerge
	}
	patch, _ := launchDarklyObjectArray(input["patch"], "patch")
	body := launchDarklyCompact(map[string]any{"comment": input["comment"], "patch": patch})
	if _, exists := body["patch"]; !exists {
		body["patch"] = []any{}
	}
	return body, launchDarklyJSON
}
