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

const circleciAPIBaseURL = "https://circleci.com/api/v2"

// circleciRequest is one CircleCI API call before it is sent.
type circleciRequest struct {
	method             string
	path               string
	query              url.Values
	body               map[string]any
	notFoundInvalidArg bool
}

// circleciExecutor implements the CircleCI project, pipeline, workflow, job
// and insights reads plus pipeline triggering and env var listing.
type circleciExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCircleciExecutor() *circleciExecutor {
	return &circleciExecutor{client: http.DefaultClient, baseURL: circleciAPIBaseURL}
}

func (e *circleciExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var call circleciRequest
	switch req.ActionID {
	case "circleci.get_current_user":
		call = circleciRequest{method: http.MethodGet, path: "/me"}
	case "circleci.get_project":
		slug, err := circleciProjectSlug(req.Input)
		if err != nil {
			return nil, err
		}
		call = circleciRequest{method: http.MethodGet, path: "/project/" + providers.JSEncode(slug), notFoundInvalidArg: true}
	case "circleci.list_pipelines_for_project":
		slug, err := circleciProjectSlug(req.Input)
		if err != nil {
			return nil, err
		}
		call = circleciRequest{
			method:             http.MethodGet,
			path:               "/project/" + providers.JSEncode(slug) + "/pipeline",
			query:              circleciQuery(req.Input, "branch", "pageToken"),
			notFoundInvalidArg: true,
		}
		call.query = circleciRename(call.query, "pageToken", "page-token")
	case "circleci.get_pipeline":
		id, err := providers.ProviderInputString(req.Input, "pipelineId")
		if err != nil {
			return nil, err
		}
		call = circleciRequest{method: http.MethodGet, path: "/pipeline/" + providers.JSEncode(id), notFoundInvalidArg: true}
	case "circleci.list_workflows_by_pipeline":
		id, err := providers.ProviderInputString(req.Input, "pipelineId")
		if err != nil {
			return nil, err
		}
		call = circleciRequest{
			method:             http.MethodGet,
			path:               "/pipeline/" + providers.JSEncode(id) + "/workflow",
			query:              circleciRename(circleciQuery(req.Input, "pageToken"), "pageToken", "page-token"),
			notFoundInvalidArg: true,
		}
	case "circleci.get_workflow_summary":
		slug, err := circleciProjectSlug(req.Input)
		if err != nil {
			return nil, err
		}
		workflow, err := providers.ProviderInputString(req.Input, "workflowName")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if value, ok := req.Input["allBranches"]; ok {
			if flag, isBool := value.(bool); isBool {
				query.Set("all-branches", strconv.FormatBool(flag))
			}
		}
		if branch := providers.ProviderOptionalString(req.Input, "branch"); branch != "" {
			if query.Has("all-branches") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "allBranches and branch cannot be used together.")
			}
			query.Set("branch", branch)
		}
		call = circleciRequest{
			method:             http.MethodGet,
			path:               "/insights/" + providers.JSEncode(slug) + "/workflows/" + providers.JSEncode(workflow) + "/summary",
			query:              query,
			notFoundInvalidArg: true,
		}
	case "circleci.get_job_details", "circleci.get_job_artifacts":
		slug, err := circleciProjectSlug(req.Input)
		if err != nil {
			return nil, err
		}
		number, err := circleciPositiveInt(req.Input, "jobNumber")
		if err != nil {
			return nil, err
		}
		path := "/project/" + providers.JSEncode(slug) + "/job/" + strconv.Itoa(number)
		if req.ActionID == "circleci.get_job_artifacts" {
			path = "/project/" + providers.JSEncode(slug) + "/" + strconv.Itoa(number) + "/artifacts"
		}
		call = circleciRequest{method: http.MethodGet, path: path, notFoundInvalidArg: true}
	case "circleci.list_insights_summary":
		slug, err := circleciOrgSlug(req.Input)
		if err != nil {
			return nil, err
		}
		call = circleciRequest{
			method:             http.MethodGet,
			path:               "/insights/" + providers.JSEncode(slug) + "/summary",
			query:              circleciRename(circleciQuery(req.Input, "reportingWindow"), "reportingWindow", "reporting-window"),
			notFoundInvalidArg: true,
		}
	case "circleci.trigger_pipeline":
		slug, err := circleciProjectSlug(req.Input)
		if err != nil {
			return nil, err
		}
		branch := providers.ProviderOptionalString(req.Input, "branch")
		tag := providers.ProviderOptionalString(req.Input, "tag")
		if branch != "" && tag != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "branch and tag cannot be used together.")
		}
		body := map[string]any{}
		if branch != "" {
			body["branch"] = branch
		}
		if tag != "" {
			body["tag"] = tag
		}
		if parameters, ok := req.Input["parameters"].(map[string]any); ok && len(parameters) > 0 {
			body["parameters"] = parameters
		}
		call = circleciRequest{
			method:             http.MethodPost,
			path:               "/project/" + providers.JSEncode(slug) + "/pipeline",
			body:               body,
			notFoundInvalidArg: true,
		}
	case "circleci.list_project_env_vars":
		slug, err := circleciProjectSlug(req.Input)
		if err != nil {
			return nil, err
		}
		call = circleciRequest{method: http.MethodGet, path: "/project/" + providers.JSEncode(slug) + "/envvar", notFoundInvalidArg: true}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CircleCI", providers.APIKeyHeader("Circle-Token", ""))
	if err != nil {
		return nil, err
	}

	return e.request(ctx, auth, secret, call)
}

func (e *circleciExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret string, call circleciRequest) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + call.path
	if len(call.query) > 0 {
		target += "?" + call.query.Encode()
	}
	var body any
	if call.body != nil {
		body = call.body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  call.method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(circleciErrorMessage(payload, status), secret)
		if status == http.StatusNotFound && call.notFoundInvalidArg {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func circleciErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("CircleCI request failed with HTTP %d.", status)
}

func circleciQuery(input map[string]any, names ...string) url.Values {
	query := url.Values{}
	for _, name := range names {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}

	return query
}

func circleciRename(query url.Values, from, to string) url.Values {
	if value := query.Get(from); value != "" {
		query.Del(from)
		query.Set(to, value)
	}

	return query
}

func circleciProjectSlug(input map[string]any) (string, error) {
	raw, err := providers.ProviderInputString(input, "projectSlug")
	if err != nil {
		return "", err
	}

	return circleciNormalizeSlug(raw, "projectSlug", true)
}

func circleciOrgSlug(input map[string]any) (string, error) {
	raw, err := providers.ProviderInputString(input, "orgSlug")
	if err != nil {
		return "", err
	}

	return circleciNormalizeSlug(raw, "orgSlug", false)
}

func circleciNormalizeSlug(raw, field string, stripProjectPrefix bool) (string, error) {
	value := strings.TrimSpace(raw)
	if stripProjectPrefix {
		value = strings.TrimPrefix(value, "/project/")
		value = strings.TrimPrefix(value, "project/")
	}
	if strings.Contains(value, "%2F") || strings.Contains(value, "%2f") {
		decoded, err := url.PathUnescape(value)
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", field)
		}
		value = decoded
	}
	value = strings.Trim(value, "/")
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", field)
	}

	return value, nil
}

func circleciPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

// circleciProxy forwards caller requests to the CircleCI API v2 with the
// stored token.
type circleciProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewCircleciProxy() *circleciProxy {
	return &circleciProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Circle-Token", apiKey },
		},
		baseURL: circleciAPIBaseURL,
	}
}

func (p *circleciProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "CircleCI", providers.APIKeyHeader("Circle-Token", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": auth.HeaderValue})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CircleCI Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
