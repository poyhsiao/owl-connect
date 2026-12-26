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

const practitestAPIBaseURL = "https://api.practitest.com/api/v2"

type practitestExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPractitestExecutor() *practitestExecutor {
	return &practitestExecutor{client: http.DefaultClient, baseURL: practitestAPIBaseURL}
}

func (e *practitestExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PractiTest", providers.APIKeyHeader("PTToken", ""))
	if err != nil {
		return nil, err
	}
	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "practitest.list_projects":
		method, path = http.MethodGet, "/projects.json"
		query = practitestPageQuery(req.Input)
	case "practitest.get_project":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/projects/"+providers.JSEncode(projectID)+".json"
	case "practitest.list_tests":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/projects/"+providers.JSEncode(projectID)+"/tests.json"
		query = practitestPageQuery(req.Input)
		queryMap := map[string]string{
			"filter-id": "filterId", "autofilter-value": "autoFilterValue", "sub-autofilter-value": "subAutoFilterValue",
			"filter-user-id": "filterUserId", "name_exact": "nameExact", "name_like": "nameLike", "relationships": "relationships",
		}
		for qkey, ikey := range queryMap {
			if value := req.Input[ikey]; value != nil {
				query.Set(qkey, providers.ProviderQueryString(value))
			}
		}
		if ids, ok, err := providers.ProviderStringList(req.Input, "displayIds"); err != nil {
			return nil, err
		} else if ok {
			query.Set("display-ids", strings.Join(ids, ","))
		}
	case "practitest.create_test":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/projects/"+providers.JSEncode(projectID)+"/tests.json", practitestTestBody(req.Input, true)
	case "practitest.get_test", "practitest.update_test", "practitest.delete_test":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		testID, err := providers.ProviderInputString(req.Input, "testId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/tests/" + providers.JSEncode(testID) + ".json"
		switch req.ActionID {
		case "practitest.get_test":
			method = http.MethodGet
			if value := req.Input["relationships"]; value != nil {
				query = url.Values{"relationships": {providers.ProviderQueryString(value)}}
			}
		case "practitest.update_test":
			method, body = http.MethodPut, practitestTestBody(req.Input, false)
		case "practitest.delete_test":
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"PTToken": auth.HeaderValue, "accept": "application/json", "content-type": "application/json", "user-agent": providers.ProviderUserAgent,
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers, Body: body}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "PractiTest", secret, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent && req.ActionID == "practitest.delete_test" {
		return map[string]any{"deleted": true, "testId": providers.ProviderStringOrEmpty(req.Input["testId"])}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "PractiTest response must be an object")
	}
	switch req.ActionID {
	case "practitest.list_projects", "practitest.list_tests":
		key := "projects"
		if req.ActionID == "practitest.list_tests" {
			key = "tests"
		}
		items, ok := object["data"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "PractiTest list response is missing data.")
		}
		meta, _ := object["meta"].(map[string]any)
		pagination := map[string]any{}
		if meta != nil {
			pagination["currentPage"] = meta["current-page"]
			pagination["nextPage"] = meta["next-page"]
			pagination["previousPage"] = meta["prev-page"]
			pagination["totalPages"] = meta["total-pages"]
			pagination["totalCount"] = meta["total-count"]
		}
		return map[string]any{key: items, "pagination": pagination}, nil
	case "practitest.get_project", "practitest.create_test", "practitest.get_test", "practitest.update_test":
		key := "project"
		if req.ActionID != "practitest.get_project" {
			key = "test"
		}
		data, ok := object["data"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "PractiTest response data must be an object.")
		}
		return map[string]any{key: data}, nil
	}
	return object, nil
}

func practitestPageQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, tc := range []struct{ queryKey, inputKey string }{{"page[number]", "page"}, {"page[size]", "pageSize"}} {
		if value, ok, _ := providers.ProviderOptionalInt(input, tc.inputKey); ok {
			query.Set(tc.queryKey, strconv.Itoa(value))
		}
	}
	return query
}

func practitestTestBody(input map[string]any, includeSteps bool) map[string]any {
	attributes := providers.ProviderCompactMap(map[string]any{
		"name": input["name"], "author-id": input["authorId"], "description": input["description"],
		"test-type": input["testType"], "assigned-to-id": input["assignedToId"], "assigned-to-type": input["assignedToType"],
		"planned-execution": input["plannedExecution"], "status": input["status"], "version": input["version"],
		"priority": input["priority"], "duration-estimate": input["durationEstimate"],
		"custom-fields": input["customFields"], "automated-fields": input["automatedFields"], "tags": input["tags"],
	})
	data := map[string]any{"type": "tests", "attributes": attributes}
	if includeSteps {
		if steps, ok := input["steps"].([]any); ok {
			items := make([]any, 0, len(steps))
			for _, step := range steps {
				if record, ok := step.(map[string]any); ok {
					items = append(items, providers.ProviderCompactMap(map[string]any{
						"name": record["name"], "description": record["description"], "expected-results": record["expectedResults"],
					}))
				}
			}
			data["steps"] = map[string]any{"data": items}
		}
	}
	return map[string]any{"data": data}
}
