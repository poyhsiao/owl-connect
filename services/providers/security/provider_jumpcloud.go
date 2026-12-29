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

var jumpcloudRegionBaseURLs = map[string]string{
	"us": "https://console.jumpcloud.com/api",
	"eu": "https://console.eu.jumpcloud.com/api",
	"in": "https://console.in.jumpcloud.com/api",
}

// JumpcloudExecutor implements the JumpCloud system and user API actions.
type JumpcloudExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJumpcloudExecutor() *JumpcloudExecutor {
	return &JumpcloudExecutor{Client: http.DefaultClient, BaseURL: jumpcloudRegionBaseURLs["us"]}
}

func (e *JumpcloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "JumpCloud", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		Region string `json:"region"`
		OrgID  string `json:"orgId"`
	}
	_ = json.Unmarshal([]byte(req.Credentials), &credential)

	action := strings.TrimPrefix(req.ActionID, "jumpcloud.")
	var path string
	var list bool
	switch action {
	case "list_system_users":
		path, list = "/systemusers", true
	case "get_system_user":
		id, idErr := jumpcloudID(req.Input)
		if idErr != nil {
			return nil, idErr
		}
		path = "/systemusers/" + id
	case "list_systems":
		path, list = "/systems", true
	case "get_system":
		id, idErr := jumpcloudID(req.Input)
		if idErr != nil {
			return nil, idErr
		}
		path = "/systems/" + id
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	region := providers.ProviderOptionalString(req.Input, "region")
	if region == "" {
		region = credential.Region
	}
	if region != "" {
		if _, ok := jumpcloudRegionBaseURLs[region]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "region must be us, eu, or in.")
		}
	}
	baseURL := jumpcloudRegionBaseURLs["us"]
	if region != "" {
		baseURL = jumpcloudRegionBaseURLs[region]
	}
	if strings.TrimSpace(e.BaseURL) != "" {
		baseURL = strings.TrimRight(e.BaseURL, "/")
	}

	if list {
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok && (limit < 1 || limit > 100) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		if skip, ok, err := providers.ProviderOptionalInt(req.Input, "skip"); err != nil {
			return nil, err
		} else if ok && skip < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "skip must be a non-negative integer.")
		}
	}

	query := url.Values{}
	for _, key := range []string{"fields", "filter", "limit", "search", "skip", "sort"} {
		if value, ok := jumpcloudQueryValue(req.Input[key]); ok {
			query.Set(key, value)
		}
	}
	headers := map[string]string{
		"x-api-key":    auth.HeaderValue,
		"content-type": "application/json",
	}
	if credential.OrgID != "" {
		headers["x-org-id"] = credential.OrgID
	}
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, jumpcloudErrorMessage(payload)), apiKey)
	}
	if list {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "JumpCloud list response must be an object.")
		}
		results, _ := record["results"].([]any)
		if results == nil {
			results = []any{}
		}
		return map[string]any{
			"results": results,
			"meta":    map[string]any{"totalCount": record["totalCount"]},
			"raw":     record,
		}, nil
	}
	key := "system"
	if action == "get_system_user" {
		key = "systemUser"
	}
	return map[string]any{key: payload}, nil
}

func jumpcloudID(input map[string]any) (string, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\?#") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "id contains invalid path characters.")
	}
	return url.PathEscape(id), nil
}

func jumpcloudQueryValue(value any) (string, bool) {
	switch typed := value.(type) {
	case nil:
		return "", false
	case string:
		return typed, typed != ""
	case int:
		return strconv.Itoa(typed), true
	case float64:
		return strconv.Itoa(int(typed)), true
	default:
		return "", false
	}
}

func jumpcloudErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
