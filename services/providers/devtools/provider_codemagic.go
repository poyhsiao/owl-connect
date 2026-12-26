package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	codemagicV3BaseURL     = "https://codemagic.io"
	codemagicLegacyBaseURL = "https://api.codemagic.io"
)

// CodemagicExecutor implements Codemagic user, team, app and build actions.
type CodemagicExecutor struct {
	client        *http.Client
	baseURL       string
	legacyBaseURL string
}

func NewCodemagicExecutor() *CodemagicExecutor {
	return &CodemagicExecutor{
		client:        http.DefaultClient,
		baseURL:       codemagicV3BaseURL,
		legacyBaseURL: codemagicLegacyBaseURL,
	}
}

func (e *CodemagicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Codemagic", providers.APIKeyHeader("x-auth-token", ""))
	if err != nil {
		return nil, err
	}

	call := providers.JSONAPIRequest{
		BaseURL:            e.baseURL,
		Headers:            map[string]string{"accept": "application/json"},
		ErrorMessageFields: []string{"message", "error", "errors"},
	}
	var key string
	var listKey string

	switch req.ActionID {
	case "codemagic.get_current_user":
		call.Method, call.Path, key = http.MethodGet, "/api/v3/user", "user"
	case "codemagic.list_user_teams", "codemagic.list_user_apps":
		if err := codemagicValidatePagination(req.Input); err != nil {
			return nil, err
		}
		call.Method = http.MethodGet
		if req.ActionID == "codemagic.list_user_teams" {
			call.Path, key, listKey = "/api/v3/user/teams", "teams", "teams"
		} else {
			call.Path, key, listKey = "/api/v3/user/apps", "apps", "apps"
		}
		call.Query = codemagicPaginationQuery(req.Input)
	case "codemagic.list_team_apps":
		teamID, err := providers.ProviderInputString(req.Input, "team_id")
		if err != nil {
			return nil, err
		}
		if err := codemagicValidatePagination(req.Input); err != nil {
			return nil, err
		}
		call.Method = http.MethodGet
		call.Path = "/api/v3/teams/" + providers.JSEncode(teamID) + "/apps"
		call.Query = codemagicPaginationQuery(req.Input)
		call.Query["id"] = codemagicStringList(req.Input["id"])
		call.NotFoundAsInvalidInput = true
		key, listKey = "apps", "apps"
	case "codemagic.list_team_builds":
		teamID, err := providers.ProviderInputString(req.Input, "team_id")
		if err != nil {
			return nil, err
		}
		if err := codemagicValidatePagination(req.Input); err != nil {
			return nil, err
		}
		call.Method = http.MethodGet
		call.Path = "/api/v3/teams/" + providers.JSEncode(teamID) + "/builds"
		call.Query = url.Values{}
		for _, name := range []string{"app_id", "status", "workflow_id", "branch", "tag", "cursor"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				call.Query.Set(name, value)
			}
		}
		call.Query["label"] = codemagicStringList(req.Input["label"])
		if size, present, err := providers.ProviderOptionalInt(req.Input, "page_size"); err != nil {
			return nil, err
		} else if present {
			call.Query.Set("page_size", strconv.Itoa(size))
		}
		call.NotFoundAsInvalidInput = true
		key, listKey = "builds", "builds"
	case "codemagic.get_build":
		buildID, err := providers.ProviderInputString(req.Input, "build_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.Path, key = http.MethodGet, "/api/v3/builds/"+providers.JSEncode(buildID), "build"
		call.NotFoundAsInvalidInput = true
	case "codemagic.create_build":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		workflowID, err := providers.ProviderInputString(req.Input, "workflowId")
		if err != nil {
			return nil, err
		}
		branch := providers.ProviderOptionalString(req.Input, "branch")
		tag := providers.ProviderOptionalString(req.Input, "tag")
		if branch == "" && tag == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either branch or tag is required.")
		}
		body := map[string]any{"appId": appID, "workflowId": workflowID}
		if branch != "" {
			body["branch"] = branch
		}
		if tag != "" {
			body["tag"] = tag
		}
		if labels := codemagicStringList(req.Input["labels"]); len(labels) > 0 {
			body["labels"] = labels
		}
		if environment, ok := req.Input["environment"].(map[string]any); ok {
			body["environment"] = environment
		}
		if instance := providers.ProviderOptionalString(req.Input, "instanceType"); instance != "" {
			body["instanceType"] = instance
		}
		call.Method, call.Path, call.BaseURL, call.Body = http.MethodPost, "/builds", e.legacyBaseURL, body
	case "codemagic.cancel_build":
		buildID, err := providers.ProviderInputString(req.Input, "build_id")
		if err != nil {
			return nil, err
		}
		call.Method, call.Path, call.BaseURL = http.MethodPost, "/builds/"+providers.JSEncode(buildID)+"/cancel", e.legacyBaseURL
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  call.Method,
		URL:     codemagicTarget(call.BaseURL, call.Path, call.Query),
		Body:    call.Body,
		Headers: codemagicHeaders(auth.HeaderValue, call.Body != nil),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.JSONAPIErrorMessage(payload, status, "Codemagic", call.ErrorMessageFields), secret)
		if status == http.StatusNotFound && call.NotFoundAsInvalidInput {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if req.ActionID == "codemagic.cancel_build" {
		return map[string]any{
			"ok":               true,
			"build_id":         providers.ProviderStringOrEmpty(req.Input["build_id"]),
			"already_finished": status == http.StatusAlreadyReported,
		}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Codemagic returned a non-object JSON response.")
	}

	switch req.ActionID {
	case "codemagic.get_current_user", "codemagic.get_build":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Codemagic response is missing data.")
		}
		return map[string]any{key: data}, nil
	case "codemagic.create_build":
		buildID, ok := record["buildId"].(string)
		if !ok || buildID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Codemagic response is missing buildId.")
		}
		return map[string]any{"buildId": buildID}, nil
	}

	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Codemagic response is missing %s data.", listKey)
	}
	out := map[string]any{listKey: data}
	if req.ActionID == "codemagic.list_team_builds" {
		out["page_size"] = record["page_size"]
		out["cursor"] = providers.ProviderNullableString(record["cursor"])
	} else {
		for _, field := range []string{"page_size", "current_page", "total_pages"} {
			out[field] = record[field]
		}
	}

	return out, nil
}

func codemagicHeaders(apiKey string, hasBody bool) map[string]string {
	headers := map[string]string{
		"accept":       "application/json",
		"x-auth-token": apiKey,
	}
	if hasBody {
		headers["content-type"] = "application/json"
	}

	return headers
}

func codemagicTarget(baseURL, path string, query url.Values) string {
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	return target
}

func codemagicValidatePagination(input map[string]any) error {
	for _, name := range []string{"page", "page_size"} {
		if value, present, err := providers.ProviderOptionalInt(input, name); err != nil {
			return err
		} else if present && value < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
		}
	}

	return nil
}

func codemagicPaginationQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, name := range []string{"page", "page_size"} {
		if value, present, err := providers.ProviderOptionalInt(input, name); err == nil && present {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return query
}

func codemagicStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, providers.ProviderStringValue(item))
	}

	return out
}
