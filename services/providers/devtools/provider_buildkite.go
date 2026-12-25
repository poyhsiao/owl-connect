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

const buildkiteBaseURL = "https://api.buildkite.com/v2"

// buildkiteExecutor implements the Buildkite organization, pipeline and build actions.
type buildkiteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBuildkiteExecutor() *buildkiteExecutor {
	return &buildkiteExecutor{client: http.DefaultClient, baseURL: buildkiteBaseURL}
}

func (e *buildkiteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "buildkite.get_current_access_token", "buildkite.get_current_user",
		"buildkite.list_organizations", "buildkite.get_organization",
		"buildkite.list_pipelines", "buildkite.get_pipeline",
		"buildkite.list_builds_for_organization", "buildkite.list_builds_for_pipeline",
		"buildkite.get_build", "buildkite.create_build",
		"buildkite.cancel_build", "buildkite.rebuild_build":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Buildkite", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "buildkite.get_current_access_token":
		return e.simple(ctx, http.MethodGet, "/access-token", nil, nil, auth, secret, false)
	case "buildkite.get_current_user":
		return e.simple(ctx, http.MethodGet, "/user", nil, nil, auth, secret, false)
	case "buildkite.list_organizations":
		return e.list(ctx, "/organizations", "organizations", buildkitePaginationQuery(req.Input), auth, secret, false)
	case "buildkite.get_organization":
		slug, err := providers.ProviderInputString(req.Input, "org_slug")
		if err != nil {
			return nil, err
		}
		return e.simple(ctx, http.MethodGet, "/organizations/"+url.PathEscape(slug), nil, nil, auth, secret, true)
	case "buildkite.list_pipelines":
		slug, err := providers.ProviderInputString(req.Input, "org_slug")
		if err != nil {
			return nil, err
		}
		query := buildkitePaginationQuery(req.Input)
		if value := providers.ProviderOptionalString(req.Input, "name"); value != "" {
			query.Set("name", value)
		}
		if value := providers.ProviderOptionalString(req.Input, "repository"); value != "" {
			query.Set("repository", value)
		}
		return e.list(ctx, "/organizations/"+url.PathEscape(slug)+"/pipelines", "pipelines", query, auth, secret, true)
	case "buildkite.get_pipeline":
		slug, err := providers.ProviderInputString(req.Input, "org_slug")
		if err != nil {
			return nil, err
		}
		pipeline, err := providers.ProviderInputString(req.Input, "pipeline_slug")
		if err != nil {
			return nil, err
		}
		return e.simple(ctx, http.MethodGet, "/organizations/"+url.PathEscape(slug)+"/pipelines/"+url.PathEscape(pipeline), nil, nil, auth, secret, true)
	case "buildkite.list_builds_for_organization":
		slug, err := providers.ProviderInputString(req.Input, "org_slug")
		if err != nil {
			return nil, err
		}
		query, err := buildkiteBuildListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, "/organizations/"+url.PathEscape(slug)+"/builds", "builds", query, auth, secret, true)
	case "buildkite.list_builds_for_pipeline":
		slug, err := providers.ProviderInputString(req.Input, "org_slug")
		if err != nil {
			return nil, err
		}
		pipeline, err := providers.ProviderInputString(req.Input, "pipeline_slug")
		if err != nil {
			return nil, err
		}
		query, err := buildkiteBuildListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, "/organizations/"+url.PathEscape(slug)+"/pipelines/"+url.PathEscape(pipeline)+"/builds", "builds", query, auth, secret, true)
	case "buildkite.get_build":
		path, err := buildkiteBuildPath(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if value, ok := req.Input["include_retried_jobs"].(bool); ok {
			query.Set("include_retried_jobs", strconv.FormatBool(value))
		}
		if value, ok := req.Input["include_test_engine"].(bool); ok {
			query.Set("include_test_engine", strconv.FormatBool(value))
		}
		return e.simple(ctx, http.MethodGet, path, query, nil, auth, secret, true)
	case "buildkite.create_build":
		path, err := buildkitePipelinePath(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := buildkiteCreateBuildBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.simple(ctx, http.MethodPost, path+"/builds", nil, body, auth, secret, true)
	case "buildkite.cancel_build":
		path, err := buildkiteBuildPath(req.Input)
		if err != nil {
			return nil, err
		}
		return e.simple(ctx, http.MethodPut, path+"/cancel", nil, nil, auth, secret, true)
	default:
		path, err := buildkiteBuildPath(req.Input)
		if err != nil {
			return nil, err
		}
		return e.simple(ctx, http.MethodPut, path+"/rebuild", nil, nil, auth, secret, true)
	}
}

func (e *buildkiteExecutor) simple(ctx context.Context, method, path string, query url.Values, body any, auth providers.APIKeyAuth, secret string, notFound bool) (any, error) {
	raw, _, err := e.call(ctx, method, path, query, body, auth, secret, notFound)
	if err != nil {
		return nil, err
	}

	return buildkiteJSON(raw)
}

func (e *buildkiteExecutor) list(ctx context.Context, path, fieldName string, query url.Values, auth providers.APIKeyAuth, secret string, notFound bool) (any, error) {
	raw, header, err := e.call(ctx, http.MethodGet, path, query, nil, auth, secret, notFound)
	if err != nil {
		return nil, err
	}
	payload, err := buildkiteJSON(raw)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Buildkite list response must be an array.")
	}

	return map[string]any{
		fieldName: items,
		"links":   buildkitePaginationLinks(header.Get("Link")),
	}, nil
}

func (e *buildkiteExecutor) call(ctx context.Context, method, path string, query url.Values, body any, auth providers.APIKeyAuth, secret string, notFound bool) ([]byte, http.Header, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	header := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := buildkiteErrorMessage(raw, status)
		if notFound && status == http.StatusNotFound {
			return nil, nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
		if status == http.StatusUnprocessableEntity {
			return nil, nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
		return nil, nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return raw, header, nil
}

func buildkiteJSON(raw []byte) (any, error) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Buildkite returned invalid JSON.")
	}
	if value == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Buildkite returned an empty response.")
	}

	return value, nil
}

func buildkiteErrorMessage(raw []byte, status int) string {
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		if record, ok := payload.(map[string]any); ok {
			if message, ok := record["message"].(string); ok && message != "" {
				return message
			}
			if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
				if message, ok := errors[0].(string); ok && message != "" {
					return message
				}
				if entry, ok := errors[0].(map[string]any); ok {
					if message, ok := entry["message"].(string); ok && message != "" {
						return message
					}
				}
			}
		}
	}

	return fmt.Sprintf("Buildkite request failed with status %d", status)
}

func buildkitePaginationQuery(input map[string]any) url.Values {
	query := url.Values{}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok && page > 0 {
		query.Set("page", strconv.Itoa(page))
	}
	if perPage, ok, err := providers.ProviderOptionalInt(input, "per_page"); err == nil && ok && perPage > 0 && perPage <= 100 {
		query.Set("per_page", strconv.Itoa(perPage))
	}

	return query
}

func buildkiteBuildListQuery(input map[string]any) (url.Values, error) {
	query := buildkitePaginationQuery(input)
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok && page <= 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
	}
	if perPage, ok, err := providers.ProviderOptionalInt(input, "per_page"); err == nil && ok && (perPage <= 0 || perPage > 100) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "per_page must be less than or equal to 100.")
	}
	for _, name := range []string{"branch", "commit", "created_from", "created_to", "finished_from", "state"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if value, ok := input["include_retried_jobs"].(bool); ok {
		query.Set("include_retried_jobs", strconv.FormatBool(value))
	}

	return query, nil
}

func buildkitePipelinePath(input map[string]any) (string, error) {
	slug, err := providers.ProviderInputString(input, "org_slug")
	if err != nil {
		return "", err
	}
	pipeline, err := providers.ProviderInputString(input, "pipeline_slug")
	if err != nil {
		return "", err
	}

	return "/organizations/" + url.PathEscape(slug) + "/pipelines/" + url.PathEscape(pipeline), nil
}

func buildkiteBuildPath(input map[string]any) (string, error) {
	base, err := buildkitePipelinePath(input)
	if err != nil {
		return "", err
	}
	number, ok, err := providers.ProviderOptionalInt(input, "number")
	if err != nil {
		return "", err
	}
	if !ok || number <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "number must be a positive integer.")
	}

	return base + "/builds/" + strconv.Itoa(number), nil
}

func buildkiteCreateBuildBody(input map[string]any) (map[string]any, error) {
	commit, err := providers.ProviderInputString(input, "commit")
	if err != nil {
		return nil, err
	}
	branch, err := providers.ProviderInputString(input, "branch")
	if err != nil {
		return nil, err
	}

	body := map[string]any{"commit": commit, "branch": branch}
	if value := providers.ProviderOptionalString(input, "message"); value != "" {
		body["message"] = value
	}
	for _, name := range []string{"author", "env", "meta_data"} {
		if record, ok := input[name].(map[string]any); ok {
			body[name] = record
		}
	}
	for _, name := range []string{"clean_checkout", "ignore_pipeline_branch_filters"} {
		if value, ok := input[name].(bool); ok {
			body[name] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "pull_request_id"); err != nil {
		return nil, err
	} else if ok {
		if value <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pull_request_id must be a positive integer.")
		}
		body["pull_request_id"] = value
	}
	for _, name := range []string{"pull_request_base_branch", "pull_request_repository"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			body[name] = value
		}
	}
	if labels, ok := input["pull_request_labels"].([]any); ok {
		values := make([]string, 0, len(labels))
		for _, label := range labels {
			values = append(values, providers.ProviderStringValue(label))
		}
		body["pull_request_labels"] = values
	}

	return body, nil
}

func buildkitePaginationLinks(header string) map[string]any {
	links := map[string]any{"next": nil, "prev": nil, "first": nil, "last": nil}
	for _, entry := range strings.Split(header, ",") {
		entry = strings.TrimSpace(entry)
		separator := strings.Index(entry, ";")
		if separator == -1 {
			continue
		}
		urlPart := strings.TrimSpace(entry[:separator])
		relPart := strings.TrimSpace(entry[separator+1:])
		if !strings.HasPrefix(urlPart, "<") || !strings.HasSuffix(urlPart, ">") {
			continue
		}
		marker := `rel="`
		start := strings.Index(relPart, marker)
		if start == -1 {
			continue
		}
		start += len(marker)
		end := strings.Index(relPart[start:], `"`)
		if end == -1 {
			continue
		}
		rel := relPart[start : start+end]
		if _, ok := links[rel]; ok {
			links[rel] = urlPart[1 : len(urlPart)-1]
		}
	}

	return links
}
