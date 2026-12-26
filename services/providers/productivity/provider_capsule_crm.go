package productivity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const capsuleCRMAPIBaseURL = "https://api.capsulecrm.com/api/v2"

// capsuleCRMExecutor implements the Capsule CRM REST actions.
type capsuleCRMExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCapsuleCRMExecutor() *capsuleCRMExecutor {
	return &capsuleCRMExecutor{client: http.DefaultClient, baseURL: capsuleCRMAPIBaseURL}
}

func (e *capsuleCRMExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "capsule_crm.list_parties", "capsule_crm.search_parties", "capsule_crm.get_party",
		"capsule_crm.create_party", "capsule_crm.update_party", "capsule_crm.delete_party",
		"capsule_crm.list_opportunities", "capsule_crm.search_opportunities", "capsule_crm.get_opportunity",
		"capsule_crm.create_opportunity", "capsule_crm.update_opportunity", "capsule_crm.delete_opportunity",
		"capsule_crm.list_tasks", "capsule_crm.get_task", "capsule_crm.create_task",
		"capsule_crm.update_task", "capsule_crm.delete_task",
		"capsule_crm.list_users", "capsule_crm.get_current_user", "capsule_crm.list_categories",
		"capsule_crm.list_countries", "capsule_crm.list_currencies", "capsule_crm.list_pipelines",
		"capsule_crm.list_pipeline_milestones", "capsule_crm.list_stages":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Capsule CRM", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	output, err := e.run(ctx, req, auth.HeaderValue)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return output, nil
}

func (e *capsuleCRMExecutor) run(ctx context.Context, req contract.ExecuteRequest, authorization string) (any, error) {
	input := req.Input
	query, err := capsuleCRMListQuery(input)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "capsule_crm.list_parties":
		return e.requestList(ctx, authorization, "/parties", "parties", query)
	case "capsule_crm.search_parties":
		return e.requestList(ctx, authorization, "/parties/search", "parties", query)
	case "capsule_crm.get_party":
		path, err := capsuleCRMItemPath("/parties", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, path, "party", http.MethodGet, nil, nil)
	case "capsule_crm.create_party":
		body, err := capsuleCRMBody("party", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, "/parties", "party", http.MethodPost, body, nil)
	case "capsule_crm.update_party":
		path, err := capsuleCRMItemPath("/parties", input)
		if err != nil {
			return nil, err
		}
		body, err := capsuleCRMBody("party", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, path, "party", http.MethodPut, body, nil)
	case "capsule_crm.delete_party":
		return e.delete(ctx, authorization, "/parties", input)

	case "capsule_crm.list_opportunities":
		return e.requestList(ctx, authorization, "/opportunities", "opportunities", query)
	case "capsule_crm.search_opportunities":
		return e.requestList(ctx, authorization, "/opportunities/search", "opportunities", query)
	case "capsule_crm.get_opportunity":
		path, err := capsuleCRMItemPath("/opportunities", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, path, "opportunity", http.MethodGet, nil, nil)
	case "capsule_crm.create_opportunity":
		body, err := capsuleCRMBody("opportunity", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, "/opportunities", "opportunity", http.MethodPost, body, nil)
	case "capsule_crm.update_opportunity":
		path, err := capsuleCRMItemPath("/opportunities", input)
		if err != nil {
			return nil, err
		}
		body, err := capsuleCRMBody("opportunity", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, path, "opportunity", http.MethodPut, body, nil)
	case "capsule_crm.delete_opportunity":
		return e.delete(ctx, authorization, "/opportunities", input)

	case "capsule_crm.list_tasks":
		return e.requestList(ctx, authorization, "/tasks", "tasks", query)
	case "capsule_crm.get_task":
		path, err := capsuleCRMItemPath("/tasks", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, path, "task", http.MethodGet, nil, nil)
	case "capsule_crm.create_task":
		body, err := capsuleCRMBody("task", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, "/tasks", "task", http.MethodPost, body, nil)
	case "capsule_crm.update_task":
		path, err := capsuleCRMItemPath("/tasks", input)
		if err != nil {
			return nil, err
		}
		body, err := capsuleCRMBody("task", input)
		if err != nil {
			return nil, err
		}

		return e.requestItem(ctx, authorization, path, "task", http.MethodPut, body, nil)
	case "capsule_crm.delete_task":
		return e.delete(ctx, authorization, "/tasks", input)

	case "capsule_crm.list_users":
		return e.requestList(ctx, authorization, "/users", "users", query)
	case "capsule_crm.get_current_user":
		currentQuery := url.Values{}
		if embed := capsuleCRMStringList(input["embed"]); len(embed) > 0 {
			currentQuery.Set("embed", strings.Join(embed, ","))
		}

		return e.requestItem(ctx, authorization, "/users/current", "user", http.MethodGet, nil, currentQuery)
	case "capsule_crm.list_categories":
		return e.requestList(ctx, authorization, "/categories", "categories", query)
	case "capsule_crm.list_countries":
		return e.requestList(ctx, authorization, "/countries", "countries", nil)
	case "capsule_crm.list_currencies":
		return e.requestList(ctx, authorization, "/currencies", "currencies", nil)
	case "capsule_crm.list_pipelines":
		if includeDeleted, ok := input["includeDeleted"].(bool); ok {
			query.Set("includeDeleted", strconv.FormatBool(includeDeleted))
		}

		return e.requestList(ctx, authorization, "/pipelines", "pipelines", query)
	case "capsule_crm.list_pipeline_milestones":
		pipelineID, ok, err := providers.ProviderOptionalInt(input, "pipelineId")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "capsule_crm pipelineId is required")
		}

		return e.requestList(ctx, authorization, "/pipelines/"+strconv.Itoa(pipelineID)+"/milestones", "milestones", query)
	default: // capsule_crm.list_stages
		if status := strings.TrimSpace(providers.ProviderOptionalString(input, "status")); status != "" {
			query.Set("status", status)
		}
		if includeOnDeletedBoard, ok := input["includeOnDeletedBoard"].(bool); ok {
			query.Set("includeOnDeletedBoard", strconv.FormatBool(includeOnDeletedBoard))
		}
		path := "/stages"
		if boardID, ok, err := providers.ProviderOptionalInt(input, "boardId"); err != nil {
			return nil, err
		} else if ok {
			path = "/boards/" + strconv.Itoa(boardID) + "/stages"
		}

		return e.requestList(ctx, authorization, path, "stages", query)
	}
}

func capsuleCRMListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if perPage, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
		return nil, err
	} else if ok {
		query.Set("perPage", strconv.Itoa(perPage))
	}
	if since := strings.TrimSpace(providers.ProviderOptionalString(input, "since")); since != "" {
		query.Set("since", since)
	}
	if text := strings.TrimSpace(providers.ProviderOptionalString(input, "q")); text != "" {
		query.Set("q", text)
	}
	if embed := capsuleCRMStringList(input["embed"]); len(embed) > 0 {
		query.Set("embed", strings.Join(embed, ","))
	}
	if status := capsuleCRMStringList(input["status"]); len(status) > 0 {
		query.Set("status", strings.Join(status, ","))
	}

	return query, nil
}

func capsuleCRMItemPath(prefix string, input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "capsule_crm id is required")
	}

	return prefix + "/" + strconv.Itoa(id), nil
}

func capsuleCRMBody(name string, input map[string]any) (map[string]any, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "capsule_crm %s is required", name)
	}

	return map[string]any{name: value}, nil
}

func (e *capsuleCRMExecutor) delete(ctx context.Context, authorization, prefix string, input map[string]any) (any, error) {
	path, err := capsuleCRMItemPath(prefix, input)
	if err != nil {
		return nil, err
	}
	if _, err := e.requestJSON(ctx, authorization, path, http.MethodDelete, nil, nil); err != nil {
		return nil, err
	}

	return map[string]any{"deleted": true}, nil
}

func (e *capsuleCRMExecutor) requestList(
	ctx context.Context,
	authorization, path, propertyName string,
	query url.Values,
) (any, error) {
	var headers http.Header
	payload, err := e.requestJSONWithHeaders(ctx, authorization, path, http.MethodGet, nil, query, &headers)
	if err != nil {
		return nil, err
	}
	items, ok := payload[propertyName].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "capsule_crm %s %s returned invalid array", path, propertyName)
	}

	return map[string]any{
		propertyName: items,
		"pagination": capsuleCRMPagination(headers),
	}, nil
}

func (e *capsuleCRMExecutor) requestItem(
	ctx context.Context,
	authorization, path, propertyName, method string,
	body any,
	query url.Values,
) (any, error) {
	payload, err := e.requestJSON(ctx, authorization, path, method, body, query)
	if err != nil {
		return nil, err
	}
	item, ok := payload[propertyName].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "capsule_crm %s %s returned invalid object", path, propertyName)
	}

	return map[string]any{propertyName: item}, nil
}

func (e *capsuleCRMExecutor) requestJSON(
	ctx context.Context,
	authorization, path, method string,
	body any,
	query url.Values,
) (map[string]any, error) {
	return e.requestJSONWithHeaders(ctx, authorization, path, method, body, query, nil)
}

func (e *capsuleCRMExecutor) requestJSONWithHeaders(
	ctx context.Context,
	authorization, path, method string,
	body any,
	query url.Values,
	headers *http.Header,
) (map[string]any, error) {
	base := e.baseURL
	if strings.TrimSpace(base) == "" {
		base = capsuleCRMAPIBaseURL
	}
	requestURL := strings.TrimRight(base, "/") + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            requestURL,
		Body:           body,
		Headers:        map[string]string{"authorization": authorization, "content-type": "application/json"},
		ResponseHeader: headers,
	})
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent {
		return map[string]any{}, nil
	}

	var payload map[string]any
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 {
		if err := json.Unmarshal(trimmed, &payload); err != nil {
			if status < 200 || status >= 300 {
				return nil, providers.ProviderStatusError(status, string(trimmed))
			}

			return nil, contract.Errorf(contract.ErrProviderRequest, "capsule_crm returned invalid JSON")
		}
	} else {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		message := capsuleCRMErrorMessage(payload)
		if message == "" {
			message = "Capsule CRM request failed with HTTP " + strconv.Itoa(status)
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			message = "capsule_crm authentication failed: " + message
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func capsuleCRMErrorMessage(payload map[string]any) string {
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func capsuleCRMPagination(headers http.Header) map[string]any {
	pagination := map[string]any{}
	if value := capsuleCRMHeaderInt(headers.Get("X-Pagination-Page")); value != nil {
		pagination["page"] = *value
	}
	if value := capsuleCRMHeaderInt(headers.Get("X-Pagination-Per-Page")); value != nil {
		pagination["perPage"] = *value
	}
	if value := capsuleCRMHeaderInt(headers.Get("X-Pagination-Total-Pages")); value != nil {
		pagination["totalPages"] = *value
	}
	if value := capsuleCRMHeaderInt(headers.Get("X-Pagination-Total-Records")); value != nil {
		pagination["totalRecords"] = *value
	}
	links := capsuleCRMLinks(headers.Get("Link"))
	if next, ok := links["next"]; ok {
		pagination["nextUrl"] = next
	}
	if prev, ok := links["prev"]; ok {
		pagination["previousUrl"] = prev
	}

	return pagination
}

func capsuleCRMHeaderInt(value string) *int {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}

	return &parsed
}

func capsuleCRMLinks(value string) map[string]string {
	links := map[string]string{}
	for _, part := range strings.Split(value, ",") {
		sections := strings.Split(part, ";")
		rawURL := strings.TrimSpace(sections[0])
		rel := ""
		for _, section := range sections[1:] {
			section = strings.TrimSpace(section)
			if strings.HasPrefix(section, `rel="`) && strings.HasSuffix(section, `"`) {
				rel = section[5 : len(section)-1]
				break
			}
		}
		if rel == "" || !strings.HasPrefix(rawURL, "<") || !strings.HasSuffix(rawURL, ">") {
			continue
		}
		links[rel] = rawURL[1 : len(rawURL)-1]
	}

	return links
}

func capsuleCRMStringList(value any) []string {
	items, _ := value.([]any)
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			continue
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			result = append(result, text)
		}
	}

	return result
}
