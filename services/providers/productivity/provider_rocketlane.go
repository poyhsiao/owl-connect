package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const rocketlaneAPIBaseURL = "https://api.rocketlane.com/api"

type rocketlaneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRocketlaneExecutor() *rocketlaneExecutor {
	return &rocketlaneExecutor{client: http.DefaultClient, baseURL: rocketlaneAPIBaseURL}
}

type rocketlaneRoute struct {
	path      string
	idKey     string
	objectKey string
	listKey   string
	queryKeys map[string]string
	arrayKeys map[string]string
	boolKeys  map[string]string
	intKeys   map[string]string
}

var rocketlaneCommonQuery = map[string]string{
	"pageSize": "pageSize", "pageToken": "pageToken", "includeFields": "includeFields",
	"includeAllFields": "includeAllFields", "sortBy": "sortBy", "sortOrder": "sortOrder", "match": "match",
}
var rocketlaneCommonArrays = map[string]string{"includeFields": "includeFields"}
var rocketlaneCommonBools = map[string]string{"includeAllFields": "includeAllFields"}
var rocketlaneCommonInts = map[string]string{"pageSize": "pageSize"}

var rocketlaneRoutes = map[string]rocketlaneRoute{
	"rocketlane.get_project": {
		path: "/1.0/projects/", idKey: "projectId", objectKey: "project",
		queryKeys: rocketlaneCommonQuery, arrayKeys: rocketlaneCommonArrays,
		boolKeys: rocketlaneCommonBools, intKeys: rocketlaneCommonInts,
	},
	"rocketlane.get_task": {
		path: "/1.0/tasks/", idKey: "taskId", objectKey: "task",
		queryKeys: rocketlaneCommonQuery, arrayKeys: rocketlaneCommonArrays,
		boolKeys: rocketlaneCommonBools, intKeys: rocketlaneCommonInts,
	},
	"rocketlane.get_user": {
		path: "/1.0/users/", idKey: "userId", objectKey: "user",
		queryKeys: rocketlaneCommonQuery, arrayKeys: rocketlaneCommonArrays,
		boolKeys: rocketlaneCommonBools, intKeys: rocketlaneCommonInts,
	},
	"rocketlane.list_projects": {
		path: "/1.0/projects", listKey: "projects",
		queryKeys: map[string]string{
			"pageSize": "pageSize", "pageToken": "pageToken", "includeFields": "includeFields",
			"includeAllFields": "includeAllFields", "sortBy": "sortBy", "sortOrder": "sortOrder", "match": "match",
			"projectNameEq": "projectName.eq", "projectNameContains": "projectName.cn",
			"statusEq": "status.eq", "statusOneOf": "status.oneOf",
			"startDateGt": "startDate.gt", "startDateGe": "startDate.ge", "dueDateLt": "dueDate.lt",
			"customerIdEq": "customerId.eq",
		},
		arrayKeys: map[string]string{"includeFields": "includeFields", "statusOneOf": "status.oneOf"},
		boolKeys:  map[string]string{"includeAllFields": "includeAllFields"},
		intKeys:   map[string]string{"pageSize": "pageSize", "customerIdEq": "customerId.eq"},
	},
	"rocketlane.list_tasks": {
		path: "/1.0/tasks", listKey: "tasks",
		queryKeys: map[string]string{
			"pageSize": "pageSize", "pageToken": "pageToken", "includeFields": "includeFields",
			"includeAllFields": "includeAllFields", "sortBy": "sortBy", "sortOrder": "sortOrder", "match": "match",
			"taskNameEq": "taskName.eq", "taskNameContains": "taskName.cn",
			"taskStatusEq": "task.status.eq", "taskStatusOneOf": "task.status.oneOf",
			"projectIdEq": "projectId.eq", "startDateGt": "startDate.gt", "dueDateLt": "dueDate.lt",
			"atRiskEq": "atRisk.eq",
		},
		arrayKeys: map[string]string{"includeFields": "includeFields", "taskStatusOneOf": "task.status.oneOf"},
		boolKeys:  map[string]string{"includeAllFields": "includeAllFields", "atRiskEq": "atRisk.eq"},
		intKeys:   map[string]string{"pageSize": "pageSize", "projectIdEq": "projectId.eq"},
	},
	"rocketlane.list_users": {
		path: "/1.0/users", listKey: "users",
		queryKeys: map[string]string{
			"pageSize": "pageSize", "pageToken": "pageToken", "includeFields": "includeFields",
			"includeAllFields": "includeAllFields", "sortBy": "sortBy", "sortOrder": "sortOrder", "match": "match",
			"firstNameEq": "firstName.eq", "firstNameContains": "firstName.cn",
			"emailEq": "email.eq", "emailContains": "email.cn",
			"statusEq": "status.eq", "statusOneOf": "status.oneOf", "typeEq": "type.eq",
			"permissionIdEq": "permissionId.eq",
		},
		arrayKeys: map[string]string{
			"includeFields": "includeFields", "statusEq": "status.eq",
			"statusOneOf": "status.oneOf", "typeEq": "type.eq",
		},
		boolKeys: map[string]string{"includeAllFields": "includeAllFields"},
		intKeys:  map[string]string{"pageSize": "pageSize", "permissionIdEq": "permissionId.eq"},
	},
}

func (e *rocketlaneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := rocketlaneRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Rocketlane", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.idKey != "" {
		id, err := providers.ProviderRequiredInt(input, route.idKey)
		if err != nil {
			return nil, err
		}
		path += strconv.Itoa(id)
	}
	query := url.Values{}
	for inputKey, queryKey := range route.queryKeys {
		value, exists := input[inputKey]
		if !exists || value == nil {
			continue
		}
		if _, isArray := route.arrayKeys[inputKey]; isArray {
			items, _, err := providers.ProviderOptionalStrings(input, inputKey)
			if err != nil {
				return nil, err
			}
			if len(items) > 0 {
				query.Set(queryKey, strings.Join(items, ","))
			}
			continue
		}
		if _, isBool := route.boolKeys[inputKey]; isBool {
			flag, ok, err := providers.ProviderOptionalBool(input, inputKey)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(queryKey, strconv.FormatBool(flag))
			}
			continue
		}
		if _, isInt := route.intKeys[inputKey]; isInt {
			number, ok, err := providers.ProviderOptionalInt(input, inputKey)
			if err != nil {
				return nil, err
			}
			if ok && number > 0 {
				query.Set(queryKey, strconv.Itoa(number))
			}
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			query.Set(queryKey, text)
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Rocketlane"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Rocketlane"), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rocketlane returned an invalid payload.")
	}
	if route.listKey == "" {
		return map[string]any{route.objectKey: record}, nil
	}
	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rocketlane response omitted data.")
	}
	items := make([]map[string]any, 0, len(data))
	for _, item := range data {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rocketlane response contained an invalid record.")
		}
		items = append(items, entry)
	}
	pagination, _ := record["pagination"].(map[string]any)
	return map[string]any{route.listKey: items, "pagination": pagination}, nil
}
