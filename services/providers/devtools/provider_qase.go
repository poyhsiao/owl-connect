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

const qaseAPIBaseURL = "https://api.qase.io/v1"

type qaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQaseExecutor() *qaseExecutor {
	return &qaseExecutor{client: http.DefaultClient, baseURL: qaseAPIBaseURL}
}

type qaseRoute struct {
	method    string
	path      string
	pathID    bool
	intID     bool
	suffix    string
	query     []string
	bodyKeys  []string
	required  []string
	list      bool
	idResult  string
	completed bool
	objectKey string
}

var qaseRoutes = map[string]qaseRoute{
	"qase.list_projects": {path: "/project", query: []string{"limit", "offset"}, list: true},
	"qase.get_project":   {path: "/project/", pathID: true, objectKey: "project"},
	"qase.list_cases": {
		path: "/case/", pathID: true,
		query: []string{"search", "suiteId", "status", "priority", "type", "limit", "offset"}, list: true,
	},
	"qase.get_case": {path: "/case/", pathID: true, intID: true, objectKey: "testCase"},
	"qase.create_case": {
		method: http.MethodPost, path: "/case/", pathID: true,
		bodyKeys: []string{"title", "description", "preconditions", "postconditions", "suiteId", "isManual", "isToBeAutomated", "tags"},
		required: []string{"title"}, idResult: "caseId",
	},
	"qase.list_runs": {path: "/run/", pathID: true, query: []string{"search", "status", "limit", "offset"}, list: true},
	"qase.get_run":   {path: "/run/", pathID: true, intID: true, objectKey: "run"},
	"qase.create_run": {
		method: http.MethodPost, path: "/run/", pathID: true,
		bodyKeys: []string{"title", "description", "includeAllCases", "caseIds", "environmentId", "milestoneId", "planId", "tags"},
		required: []string{"title"}, idResult: "runId",
	},
	"qase.complete_run": {method: http.MethodPost, path: "/run/", pathID: true, intID: true, suffix: "/complete", completed: true},
}

func (e *qaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := qaseRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Qase", providers.APIKeyHeader("Token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	path := route.path
	if route.pathID {
		code, err := providers.ProviderInputString(input, "projectCode")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(code)
		if route.intID {
			idKey := "caseId"
			if strings.Contains(req.ActionID, "run") {
				idKey = "runId"
			}
			id, err := providers.ProviderRequiredInt(input, idKey)
			if err != nil {
				return nil, err
			}
			path += "/" + strconv.Itoa(id)
		}
	}
	path += route.suffix
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Token": auth.HeaderValue, "content-type": "application/json"},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if len(route.bodyKeys) > 0 {
		body := map[string]any{}
		for _, key := range route.bodyKeys {
			if value, ok := input[key]; ok {
				body[key] = value
			}
		}
		if len(body) > 0 {
			call.Body = body
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(qaseStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qase returned an invalid payload.")
	}
	if statusValue, ok := record["status"].(bool); ok && !statusValue {
		return nil, providers.ProviderRedactError(qaseStatusError(status, payload), secret)
	}
	if route.completed {
		return map[string]any{"completed": true}, nil
	}
	result, ok := record["result"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qase response omitted result.")
	}
	switch {
	case route.idResult != "":
		id, ok := providers.ProviderInteger(result["id"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qase response omitted id.")
		}
		return map[string]any{route.idResult: id}, nil
	case route.list:
		entities, ok := result["entities"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qase list response omitted entities.")
		}
		total, okTotal := providers.ProviderInteger(result["total"])
		filtered, okFiltered := providers.ProviderInteger(result["filtered"])
		count, okCount := providers.ProviderInteger(result["count"])
		if !okTotal || !okFiltered || !okCount {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qase list response omitted counts.")
		}
		return map[string]any{"total": total, "filtered": filtered, "count": count, "entities": entities}, nil
	default:
		return map[string]any{route.objectKey: result}, nil
	}
}

func qaseStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		message = providers.ProviderErrorMessage(record)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", qaseErrorMessage(message, status))
	}
	return providers.ProviderStatusError(status, message)
}

func qaseErrorMessage(message string, status int) string {
	if message == "" {
		return "Qase request failed with HTTP " + strconv.Itoa(status) + "."
	}
	return message
}
