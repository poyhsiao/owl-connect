package productivity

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

const easy8APIBaseURL = "https://www.easy8.com"

type easy8Credential struct {
	APIKey              string `json:"apiKey"`
	BaseURL             string `json:"baseUrl"`
	AllowPrivateNetwork bool
}

type easy8Executor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewEasy8Executor() *easy8Executor {
	return &easy8Executor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *easy8Executor) resolveCredential(credentials string) (easy8Credential, error) {
	credential := easy8Credential{AllowPrivateNetwork: e.AllowPrivateNetwork}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return easy8Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Easy8 Connection credential must be JSON with an apiKey and baseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	base, err := easy8NormalizeBaseURL(credential.BaseURL, e.AllowPrivateNetwork)
	if err != nil {
		return easy8Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	credential.BaseURL = base

	return credential, nil
}

func easy8NormalizeBaseURL(raw string, allowPrivate bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a valid http(s) URL.")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be the Easy8 instance root URL without a path.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must not include credentials.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must resolve to a public host.")
		}
	}

	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/"), nil
}

func (e *easy8Executor) request(ctx context.Context, credential easy8Credential, method, path string, query url.Values, body any) (any, int, error) {
	endpoint := credential.BaseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    endpoint,
		Headers: map[string]string{
			"x-redmine-api-key": credential.APIKey,
			"accept":            "application/json",
		},
	}
	if providers.ProviderBodyPresent(body) {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		payload = string(raw)
	}

	return payload, status, nil
}

func easy8ErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok {
			texts := make([]string, 0, len(errors))
			for _, item := range errors {
				if text, ok := item.(string); ok && text != "" {
					texts = append(texts, text)
				}
			}
			if len(texts) > 0 {
				return strings.Join(texts, ", ")
			}
		}
		for _, key := range []string{"error", "message"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}
	if text, ok := payload.(string); ok && text != "" {
		return text
	}

	return fmt.Sprintf("Easy8 request failed with status %d.", status)
}

func (e *easy8Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path, field string
	var query url.Values
	var body any
	switch req.ActionID {
	case "easy8.list_projects":
		path = "/projects.json"
		query, err = easy8ListQuery(req.Input)
		if err == nil {
			return e.listResult(ctx, credential, path, query, "projects")
		}
	case "easy8.list_issues":
		path = "/issues.json"
		query, err = easy8ListQuery(req.Input)
		if err == nil {
			return e.listResult(ctx, credential, path, query, "issues")
		}
	case "easy8.get_project":
		id, idErr := providers.ProviderRequiredInt(req.Input, "projectId")
		if idErr != nil {
			return nil, idErr
		}
		path, field = fmt.Sprintf("/projects/%d.json", id), "project"
	case "easy8.create_project":
		record, bodyErr := easy8ProjectBody(req.Input)
		if bodyErr != nil {
			return nil, bodyErr
		}
		method, path, body, field = http.MethodPost, "/projects.json", map[string]any{"project": record}, "project"
	case "easy8.update_project":
		id, idErr := providers.ProviderRequiredInt(req.Input, "projectId")
		if idErr != nil {
			return nil, idErr
		}
		record, bodyErr := easy8ProjectBody(req.Input)
		if bodyErr != nil {
			return nil, bodyErr
		}
		if len(record) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_project requires a field to update.")
		}
		method, path, body, field = http.MethodPut, fmt.Sprintf("/projects/%d.json", id), map[string]any{"project": record}, "project"
	case "easy8.get_issue":
		id, idErr := providers.ProviderRequiredInt(req.Input, "issueId")
		if idErr != nil {
			return nil, idErr
		}
		path, field = fmt.Sprintf("/issues/%d.json", id), "issue"
	case "easy8.create_issue":
		record, bodyErr := easy8IssueBody(req.Input)
		if bodyErr != nil {
			return nil, bodyErr
		}
		method, path, body, field = http.MethodPost, "/issues.json", map[string]any{"issue": record}, "issue"
	case "easy8.update_issue":
		id, idErr := providers.ProviderRequiredInt(req.Input, "issueId")
		if idErr != nil {
			return nil, idErr
		}
		record, bodyErr := easy8IssueBody(req.Input)
		if bodyErr != nil {
			return nil, bodyErr
		}
		if len(record) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_issue requires a field to update.")
		}
		method, path, body, field = http.MethodPut, fmt.Sprintf("/issues/%d.json", id), map[string]any{"issue": record}, "issue"
	case "easy8.delete_issue":
		id, idErr := providers.ProviderRequiredInt(req.Input, "issueId")
		if idErr != nil {
			return nil, idErr
		}
		method, path = http.MethodDelete, fmt.Sprintf("/issues/%d.json", id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Easy8 action %q.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	payload, status, err := e.request(ctx, credential, method, path, query, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, easy8ErrorMessage(payload, status)), credential.APIKey)
	}
	if req.ActionID == "easy8.delete_issue" {
		return map[string]any{"deleted": true}, nil
	}
	if field != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Easy8 response is not a JSON object.")
		}
		value, ok := record[field].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Easy8 response is missing %s.", field)
		}

		return map[string]any{field: value}, nil
	}

	return payload, nil
}

func (e *easy8Executor) listResult(ctx context.Context, credential easy8Credential, path string, query url.Values, key string) (any, error) {
	payload, status, err := e.request(ctx, credential, http.MethodGet, path, query, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, easy8ErrorMessage(payload, status)), credential.APIKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Easy8 response is not a JSON object.")
	}
	items, ok := record[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Easy8 response is missing %s.", key)
	}
	count := func(field string, fallback int) int {
		if value, ok, err := providers.ProviderOptionalInt(record, field); err == nil && ok && value >= 0 {
			return value
		}
		return fallback
	}

	return map[string]any{
		key:          items,
		"totalCount": count("total_count", len(items)),
		"offset":     count("offset", 0),
		"limit":      count("limit", len(items)),
	}, nil
}

func easy8ListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if text := providers.ProviderOptionalString(input, "query"); text != "" {
		query.Set("easy_query_q", text)
		query.Set("set_filter", "true")
	}
	for name, field := range map[string]string{"limit": "limit", "offset": "offset"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			if value < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", name)
			}
			query.Set(field, fmt.Sprint(value))
		}
	}

	return query, nil
}

func easy8Compact(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func easy8IntInput(input map[string]any, name string) (int, bool, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok {
		return 0, false, err
	}
	if value < 1 {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, true, nil
}

func easy8ProjectBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for inputName, field := range map[string]string{
		"name":         "name",
		"description":  "description",
		"startDate":    "easy_start_date",
		"dueDate":      "easy_due_date",
		"currencyCode": "easy_currency_code",
	} {
		if text := providers.ProviderOptionalString(input, inputName); text != "" {
			body[field] = text
		}
	}
	for inputName, field := range map[string]string{
		"authorId":  "author_id",
		"parentId":  "parent_id",
		"managerId": "manager_id",
		"ownerId":   "owner_id",
	} {
		value, ok, err := easy8IntInput(input, inputName)
		if err != nil {
			return nil, err
		}
		if ok {
			body[field] = value
		}
	}
	if planned, ok, err := providers.ProviderOptionalBool(input, "planned"); err != nil {
		return nil, err
	} else if ok {
		body["is_planned"] = planned
	}
	if tags, ok, err := providers.ProviderStringList(input, "tags"); err != nil {
		return nil, err
	} else if ok {
		body["tag_list"] = strings.Join(tags, ",")
	}

	return easy8Compact(body), nil
}

func easy8IssueBody(input map[string]any) (map[string]any, error) {
	textFields := map[string]string{
		"subject":        "subject",
		"description":    "description",
		"estimatedHours": "estimated_hours",
		"startDate":      "start_date",
		"dueDate":        "due_date",
		"notes":          "notes",
	}
	body := map[string]any{}
	for name, field := range textFields {
		if text := providers.ProviderOptionalString(input, name); text != "" {
			body[field] = text
		}
	}
	intFields := map[string]string{
		"projectId":     "project_id",
		"trackerId":     "tracker_id",
		"statusId":      "status_id",
		"priorityId":    "priority_id",
		"authorId":      "author_id",
		"assigneeId":    "assigned_to_id",
		"doneRatio":     "done_ratio",
		"parentIssueId": "parent_issue_id",
	}
	for name, field := range intFields {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			if value < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", name)
			}
			body[field] = value
		}
	}
	if private, ok, err := providers.ProviderOptionalBool(input, "private"); err != nil {
		return nil, err
	} else if ok {
		body["is_private"] = private
	}
	if tags, ok, err := providers.ProviderStringList(input, "tags"); err != nil {
		return nil, err
	} else if ok {
		body["tag_list"] = strings.Join(tags, ",")
	}

	return easy8Compact(body), nil
}

type easy8Proxy struct {
	providers.HTTPProxyExecutor
	AllowPrivateNetwork bool
}

func NewEasy8Proxy() *easy8Proxy {
	return &easy8Proxy{
		HTTPProxyExecutor:   *providers.NewHTTPProxyExecutor(),
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (p *easy8Proxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	var credential easy8Credential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Easy8 Connection credential must be JSON with an apiKey and baseUrl.")
	}
	base, err := easy8NormalizeBaseURL(credential.BaseURL, p.AllowPrivateNetwork)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	credential.BaseURL = base
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Easy8 Connection credential needs an apiKey.")
	}
	forward := p.HTTPProxyExecutor
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{"x-redmine-api-key": credential.APIKey, "accept": "application/json"}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": base, "apiKey": credential.APIKey})
	req.Credentials = string(raw)

	return forward.Proxy(ctx, req)
}
