package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tapdBaseURL = "https://api.tapd.cn"

type tapdExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTapdExecutor() *tapdExecutor {
	return &tapdExecutor{client: http.DefaultClient, baseURL: tapdBaseURL}
}

type tapdFamily struct {
	name    string
	path    string
	wrapper string
}

var tapdFamilies = []tapdFamily{
	{name: "stories", path: "stories", wrapper: "Story"},
	{name: "bugs", path: "bugs", wrapper: "Bug"},
	{name: "tasks", path: "tasks", wrapper: "Task"},
	{name: "iterations", path: "iterations", wrapper: "Iteration"},
	{name: "wikis", path: "tapd_wikis", wrapper: "Wiki"},
}

var tapdReservedFilters = map[string]bool{
	"workspace_id": true, "page": true, "limit": true, "fields": true, "order": true, "format": true,
}

func (e *tapdExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey  string `json:"apiKey"`
		APIUser string `json:"apiUser"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.APIUser) == "" ||
		strings.Contains(credential.APIUser, ":") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The TAPD Connection credential must be JSON with an apiKey and apiUser.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(credential.APIUser)+":"+secret))
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, wrapper, isCount, isGetProject, err := tapdResolveAction(req.ActionID)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if filters, ok, err := providers.ProviderObject(input, "filters"); err != nil {
		return nil, err
	} else if ok {
		for key, value := range filters {
			if tapdReservedFilters[key] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters must not contain %s.", key)
			}
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	for key, value := range input {
		if key != "filters" && value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	if !isCount && !isGetProject && req.ActionID != "tapd.list_projects" {
		if !query.Has("page") {
			query.Set("page", "1")
		}
		if !query.Has("limit") {
			query.Set("limit", "30")
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"accept": "application/json", "authorization": auth},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, credential.APIUser)
	}
	payload, err := providers.ProviderJSONObject(raw, "TAPD")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	apiStatus, _ := providers.ProviderInteger(payload["status"])
	if status < 200 || status >= 300 || apiStatus != 1 {
		message := providers.ProviderRESTPayloadMessage(payload)
		if message == "" {
			message = "TAPD request failed with HTTP " + http.StatusText(status)
		}
		message = providers.ProviderRedactKey(message, secret, credential.APIUser)
		if status == http.StatusUnauthorized {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	rawData := payload["data"]
	if isCount {
		data, ok := rawData.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "TAPD returned an invalid count."), secret)
		}
		count, valid := providers.ProviderInteger(data["count"])
		if !valid {
			if text, isString := data["count"].(string); isString {
				count, valid = tapdParseCount(text)
			}
		}
		if !valid || count < 0 {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "TAPD returned an invalid count."), secret)
		}
		return map[string]any{"count": count}, nil
	}
	if isGetProject {
		record, ok := tapdUnwrap(rawData, wrapper)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "TAPD project response is invalid."), secret)
		}
		return map[string]any{"project": record}, nil
	}
	items, ok := rawData.([]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "TAPD response data must be an array."), secret)
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := tapdUnwrap(item, wrapper)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "TAPD response item is invalid."), secret)
		}
		out = append(out, record)
	}
	return map[string]any{"items": out}, nil
}

func tapdResolveAction(action string) (path, wrapper string, isCount, isGetProject bool, err error) {
	if action == "tapd.list_projects" {
		return "/workspaces/projects", "Workspace", false, false, nil
	}
	if action == "tapd.get_project" {
		return "/workspaces/get_workspace_info", "Workspace", false, true, nil
	}
	isCount = strings.HasPrefix(action, "tapd.count_")
	for _, family := range tapdFamilies {
		if action == "tapd.list_"+family.name || action == "tapd.count_"+family.name {
			path = "/" + family.path
			if isCount {
				path += "/count"
			}
			return path, family.wrapper, isCount, false, nil
		}
	}
	return "", "", false, false, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func tapdParseCount(text string) (int, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false
	}
	value, err := strconv.Atoi(text)
	return value, err == nil
}

func tapdUnwrap(value any, wrapper string) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	inner, ok := record[wrapper].(map[string]any)
	if !ok {
		return nil, false
	}
	return inner, true
}
