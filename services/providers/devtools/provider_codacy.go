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

const codacyAPIBaseURL = "https://app.codacy.com"
const codacyAPIPathPrefix = "/api/v3"

// CodacyExecutor implements Codacy user, organization, analysis, tool and pattern actions.
type CodacyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCodacyExecutor() *CodacyExecutor {
	return &CodacyExecutor{client: http.DefaultClient, baseURL: codacyAPIBaseURL}
}

func (e *CodacyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, key string
	var query url.Values
	var err error
	notFoundInvalid := false

	switch req.ActionID {
	case "codacy.get_current_user":
		path, key = "/user", "user"
	case "codacy.list_user_organizations":
		path, key = "/user/organizations", "organizations"
		if provider := providers.ProviderOptionalString(req.Input, "provider"); provider != "" {
			path += "/" + providers.JSEncode(provider)
		}
		query, err = codacyPagination(req.Input)
		if err != nil {
			return nil, err
		}
	case "codacy.list_repository_analyses":
		provider, err := providers.ProviderInputString(req.Input, "provider")
		if err != nil {
			return nil, err
		}
		org, err := providers.ProviderInputString(req.Input, "remoteOrganizationName")
		if err != nil {
			return nil, err
		}
		path = "/analysis/organizations/" + providers.JSEncode(provider) + "/" + providers.JSEncode(org) + "/repositories"
		key = "repositories"
		query, err = codacyPagination(req.Input)
		if err != nil {
			return nil, err
		}
		if search := providers.ProviderOptionalString(req.Input, "search"); search != "" {
			query.Set("search", search)
		}
		if segments := providers.ProviderOptionalString(req.Input, "segments"); segments != "" {
			query.Set("segments", segments)
		}
		notFoundInvalid = true
	case "codacy.get_repository_analysis":
		provider, err := providers.ProviderInputString(req.Input, "provider")
		if err != nil {
			return nil, err
		}
		org, err := providers.ProviderInputString(req.Input, "remoteOrganizationName")
		if err != nil {
			return nil, err
		}
		repo, err := providers.ProviderInputString(req.Input, "repositoryName")
		if err != nil {
			return nil, err
		}
		path = "/analysis/organizations/" + providers.JSEncode(provider) + "/" + providers.JSEncode(org) +
			"/repositories/" + providers.JSEncode(repo)
		key = "repository"
		if branch := providers.ProviderOptionalString(req.Input, "branch"); branch != "" {
			query = url.Values{"branch": {branch}}
		}
		notFoundInvalid = true
	case "codacy.list_tools":
		path, key = "/tools", "tools"
		query, err = codacyPagination(req.Input)
		if err != nil {
			return nil, err
		}
	case "codacy.list_languages":
		path, key = "/languages/tools", "languages"
	case "codacy.list_tool_patterns":
		toolUUID, err := providers.ProviderInputString(req.Input, "toolUuid")
		if err != nil {
			return nil, err
		}
		path = "/tools/" + providers.JSEncode(toolUUID) + "/patterns"
		key = "patterns"
		query, err = codacyPagination(req.Input)
		if err != nil {
			return nil, err
		}
		if enabled, ok := req.Input["enabled"].(bool); ok {
			query.Set("enabled", strconv.FormatBool(enabled))
		}
		notFoundInvalid = true
	case "codacy.get_tool_pattern":
		toolUUID, err := providers.ProviderInputString(req.Input, "toolUuid")
		if err != nil {
			return nil, err
		}
		patternID, err := providers.ProviderInputString(req.Input, "patternId")
		if err != nil {
			return nil, err
		}
		path = "/tools/" + providers.JSEncode(toolUUID) + "/patterns/" + providers.JSEncode(patternID)
		key = "pattern"
		notFoundInvalid = true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Codacy", providers.APIKeyHeader("api-token", ""))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Codacy", providers.JSONAPIRequest{
		Method:                 http.MethodGet,
		BaseURL:                strings.TrimRight(e.baseURL, "/") + codacyAPIPathPrefix,
		Path:                   path,
		Query:                  query,
		ErrorMessageFields:     []string{"message", "error", "code"},
		NotFoundAsInvalidInput: notFoundInvalid,
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Codacy returned a non-object JSON response.")
	}

	out := map[string]any{}
	if key == "user" || key == "repository" || key == "pattern" {
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Codacy response is missing %s data.", key)
		}
		return map[string]any{key: data}, nil
	}
	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Codacy response is missing %s data.", key)
	}
	out[key] = data
	if key != "languages" {
		out["pagination"] = providers.ProviderNullableObject(record["pagination"])
	}

	return out, nil
}

func codacyPagination(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		query.Set("cursor", cursor)
	}
	if limit, present, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if present {
		if limit < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}

	return query, nil
}
