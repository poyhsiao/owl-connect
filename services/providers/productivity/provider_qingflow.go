package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const qingflowAPIBaseURL = "https://api.qingflow.com"

type qingflowExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQingflowExecutor() *qingflowExecutor {
	return &qingflowExecutor{client: http.DefaultClient, baseURL: qingflowAPIBaseURL}
}

type qingflowRoute struct {
	method          string
	path            string
	suffix          string
	appKey          bool
	applyID         bool
	applyIDAfterApp bool
	query           []string
	body            func(input map[string]any) any
	envelope        bool
	page            bool
	items           string
	arrayResult     bool
	custom          string
}

var qingflowRoutes = map[string]qingflowRoute{
	"qingflow.list_apps":               {path: "/app", query: []string{"userId", "favoritesOnly"}, custom: "list_apps"},
	"qingflow.get_form":                {path: "/app/", appKey: true, suffix: "/form", envelope: true},
	"qingflow.list_records":            {path: "/app/", appKey: true, suffix: "/apply/filter", method: http.MethodPost, body: qingflowRecordFilterBody, page: true},
	"qingflow.get_record":              {path: "/", appKey: true, applyID: true},
	"qingflow.create_record":           {path: "/app/", appKey: true, suffix: "/apply", method: http.MethodPost, body: qingflowCreateRecordBody, custom: "mutation"},
	"qingflow.update_record":           {path: "/", appKey: true, applyID: true, method: http.MethodPost, body: qingflowUpdateRecordBody, custom: "mutation"},
	"qingflow.get_operation_result":    {path: "/operation/", custom: "operation_result"},
	"qingflow.list_members":            {path: "/user", query: []string{"pageNumber", "pageSize"}, page: true},
	"qingflow.get_member":              {path: "/user/"},
	"qingflow.find_members":            {path: "/user/getId", query: []string{"email", "mobile"}, arrayResult: true},
	"qingflow.list_departments":        {path: "/department", query: []string{"departmentId"}, items: "department"},
	"qingflow.get_department":          {path: "/department/"},
	"qingflow.list_roles":              {path: "/role", items: "role"},
	"qingflow.list_record_comments":    {path: "/", appKey: true, applyID: true, suffix: "/comment", query: []string{"pageNumber", "pageSize"}, page: true},
	"qingflow.add_record_comment":      {path: "/", appKey: true, applyID: true, suffix: "/comment", method: http.MethodPost, body: qingflowCommentBody},
	"qingflow.list_workflow_logs":      {path: "/", appKey: true, suffix: "/workflowNodeRecord", applyIDAfterApp: true, query: []string{"pageNumber", "pageSize"}, page: true},
	"qingflow.list_record_change_logs": {path: "/", appKey: true, suffix: "/rowrecord/log", applyIDAfterApp: true, method: http.MethodPost, body: qingflowChangeLogBody, page: true},
	"qingflow.process_record":          {path: "/", appKey: true, suffix: "/audit", applyIDAfterApp: true, method: http.MethodPost, body: qingflowProcessBody, custom: "boolean"},
	"qingflow.urge_record":             {path: "/", appKey: true, applyID: true, suffix: "/urge", method: http.MethodPost, custom: "applyId"},
	"qingflow.reassign_record":         {path: "/", appKey: true, applyID: true, suffix: "/reassign", method: http.MethodPost, body: qingflowReassignBody, custom: "applyId"},
	"qingflow.rollback_record":         {path: "/", appKey: true, suffix: "/audit/rollback", applyIDAfterApp: true, method: http.MethodPost, body: qingflowRollbackBody, custom: "success"},
}

func (e *qingflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := qingflowRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Qingflow", providers.APIKeyHeader("accessToken", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if err := qingflowValidateInput(req.ActionID, input); err != nil {
		return nil, err
	}
	path := route.path
	if route.appKey {
		appKey, err := qingflowID(input, "appKey")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(appKey)
	}
	if route.applyIDAfterApp {
		applyID, err := qingflowID(input, "applyId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(applyID)
	}
	if route.applyID {
		applyID, err := qingflowID(input, "applyId")
		if err != nil {
			return nil, err
		}
		path += "/apply/" + providers.JSEncode(applyID)
	}
	path += route.suffix
	if strings.HasSuffix(route.path, "/operation/") || route.path == "/user/" || route.path == "/department/" {
		key := "requestId"
		if route.path == "/user/" {
			key = "userId"
		} else if route.path == "/department/" {
			key = "departmentId"
		}
		id, err := qingflowID(input, key)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.query {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		query.Set(key, qingflowQueryValue(key, value))
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"accessToken": auth.HeaderValue, "content-type": "application/json"},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if userID := providers.ProviderOptionalString(input, "userId"); userID != "" {
		call.Headers["userId"] = userID
	}
	if route.body != nil {
		call.Body = route.body(input)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(qingflowStatusError(status, raw), secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow returned invalid JSON.")
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow response is invalid.")
	}
	code, ok := qingflowInt(envelope["errCode"])
	if !ok {
		if code, ok = qingflowInt(envelope["errorCode"]); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow response has an invalid error code.")
		}
	}
	if code != 0 {
		return nil, providers.ProviderRedactError(qingflowAPIError(code, envelope), secret)
	}
	result := envelope["result"]
	if route.envelope {
		return map[string]any{
			"form":              providers.ProviderNullableObject(result),
			"questionRelations": providers.ProviderNullableArray(envelope["questionRelations"]),
		}, nil
	}
	switch route.custom {
	case "list_apps":
		items := qingflowItems(result, "appList")
		return map[string]any{"items": items, "totalCount": len(items)}, nil
	case "operation_result":
		return providers.ProviderCompactMap(map[string]any{
			"result":       envelope["result"],
			"memberInfo":   envelope["memberInfo"],
			"successUsers": envelope["successUsers"],
			"errorUsers":   envelope["errorUsers"],
		}), nil
	case "mutation":
		object, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow mutation response is invalid.")
		}
		requestID, ok := qingflowString(object["requestId"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow response is missing requestId.")
		}
		out := map[string]any{"requestId": requestID}
		if applyID, ok := qingflowString(object["applyId"]); ok {
			out["applyId"] = applyID
		}
		if list, ok := object["applyIds"].([]any); ok {
			ids := make([]string, 0, len(list))
			for _, value := range list {
				if text, ok := qingflowString(value); ok {
					ids = append(ids, text)
				}
			}
			out["applyIds"] = ids
		}
		return out, nil
	case "boolean":
		success := false
		switch value := result.(type) {
		case bool:
			success = value
		case string:
			success = value == "true" || value == "ture"
		default:
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow workflow command response is invalid.")
		}
		return map[string]any{"success": success}, nil
	case "applyId":
		object, _ := result.(map[string]any)
		value := result
		if object != nil {
			if id, found := object["applyId"]; found {
				value = id
			}
		}
		id, ok := qingflowString(value)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow response is missing applyId.")
		}
		return map[string]any{"applyId": id}, nil
	case "success":
		return map[string]any{"success": true}, nil
	}
	if route.page {
		page, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow page response is invalid.")
		}
		items, ok := page["result"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow page items are invalid.")
		}
		pageNum, ok1 := qingflowInt(page["pageNum"])
		pageSize, ok2 := qingflowInt(page["pageSize"])
		pageAmount, ok3 := qingflowInt(page["pageAmount"])
		resultAmount, ok4 := qingflowInt(page["resultAmount"])
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow page counts are invalid.")
		}
		return map[string]any{
			"items": items, "pageNumber": pageNum, "pageSize": pageSize,
			"pageCount": pageAmount, "totalCount": resultAmount,
		}, nil
	}
	if route.items != "" || route.arrayResult {
		items := qingflowItems(result, route.items)
		return map[string]any{"items": items, "totalCount": len(items)}, nil
	}
	object, ok := result.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qingflow response is invalid.")
	}
	key := "record"
	switch req.ActionID {
	case "qingflow.get_member":
		key = "member"
	case "qingflow.get_department":
		key = "department"
	case "qingflow.add_record_comment":
		key = "comment"
	}
	return map[string]any{key: object}, nil
}

func qingflowValidateInput(action string, input map[string]any) error {
	switch action {
	case "qingflow.list_apps":
		if favorites, _, err := providers.ProviderOptionalBool(input, "favoritesOnly"); err != nil {
			return err
		} else if favorites && providers.ProviderOptionalString(input, "userId") == "" {
			return contract.Errorf(contract.ErrInvalidInput, "userId is required when favoritesOnly is true.")
		}
	case "qingflow.list_records":
		if typ, _, err := providers.ProviderOptionalInt(input, "type"); err != nil {
			return err
		} else if typ == 1 && providers.ProviderOptionalString(input, "userId") == "" {
			return contract.Errorf(contract.ErrInvalidInput, "userId is required when type is 1.")
		}
	case "qingflow.find_members":
		if providers.ProviderOptionalString(input, "email") == "" && providers.ProviderOptionalString(input, "mobile") == "" {
			return contract.Errorf(contract.ErrInvalidInput, "email or mobile is required.")
		}
	case "qingflow.process_record":
		decision := providers.ProviderOptionalString(input, "decision")
		switch decision {
		case "submit", "approve", "reject", "start", "resubmit", "cc":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "decision must be one of submit, approve, reject, start, resubmit, cc.")
		}
		if _, ok := input["answers"]; ok && decision != "approve" && decision != "reject" {
			return contract.Errorf(contract.ErrInvalidInput, "answers are only supported for approve or reject decisions.")
		}
	case "qingflow.reassign_record":
		if _, _, err := providers.ProviderOptionalList(input, "reassignments"); err != nil {
			return err
		}
	}
	return nil
}

func qingflowQueryValue(key string, value any) string {
	switch key {
	case "favoritesOnly":
		if flag, _, err := providers.ProviderOptionalBool(map[string]any{key: value}, key); err == nil {
			if flag {
				return "1"
			}
			return "0"
		}
	case "pageNumber", "pageSize", "departmentId", "fieldId":
		if n, ok := providers.ProviderInteger(value); ok {
			return fmt.Sprint(n)
		}
	}
	return providers.ProviderStringValue(value)
}

func qingflowRecordFilterBody(input map[string]any) any {
	pageNumber := 1
	pageSize := 50
	if value, ok, err := providers.ProviderOptionalInt(input, "pageNumber"); err == nil && ok {
		pageNumber = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err == nil && ok {
		pageSize = value
	}
	body := map[string]any{"pageNum": pageNumber, "pageSize": pageSize}
	for key, target := range map[string]string{
		"type": "type", "sorts": "sorts", "queriesRelation": "queriesRel",
		"queries": "queries", "queryKey": "queryKey", "applyIds": "applyIds",
	} {
		if value, ok := input[key]; ok && value != nil {
			body[target] = value
		}
	}
	return body
}

func qingflowCreateRecordBody(input map[string]any) any {
	return providers.ProviderCompactMap(map[string]any{
		"applyUser": providers.ProviderNullableObject(input["applyUser"]),
		"answers":   input["answers"],
	})
}

func qingflowUpdateRecordBody(input map[string]any) any {
	return map[string]any{"answers": input["answers"]}
}

func qingflowCommentBody(input map[string]any) any {
	mentions := input["mentionUserIds"]
	if mentions == nil {
		mentions = []any{}
	}
	return map[string]any{"commentMsg": input["message"], "mentionUserIds": mentions}
}

func qingflowChangeLogBody(input map[string]any) any {
	pageNumber := 1
	pageSize := 50
	if value, ok, err := providers.ProviderOptionalInt(input, "pageNumber"); err == nil && ok {
		pageNumber = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err == nil && ok {
		pageSize = value
	}
	return providers.ProviderCompactMap(map[string]any{
		"fieldId": providers.ProviderNullableNumber(input["fieldId"]),
		"pageNum": pageNumber, "pageSize": pageSize,
	})
}

func qingflowProcessBody(input map[string]any) any {
	auditResult := map[string]string{
		"submit": "1", "approve": "2", "reject": "3", "start": "5", "resubmit": "6", "cc": "7",
	}[providers.ProviderOptionalString(input, "decision")]
	return providers.ProviderCompactMap(map[string]any{
		"auditResult":   auditResult,
		"auditNodeId":   providers.ProviderNullableNumber(input["auditNodeId"]),
		"auditFeedback": providers.ProviderNullableString(input["feedback"]),
		"answers":       input["answers"],
	})
}

func qingflowReassignBody(input map[string]any) any {
	list, _ := input["reassignments"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, map[string]any{"auditNodeId": entry["auditNodeId"], "userIdList": entry["userIds"]})
	}
	return map[string]any{"reassignmentInfo": out}
}

func qingflowRollbackBody(input map[string]any) any {
	return providers.ProviderCompactMap(map[string]any{
		"userId":            providers.ProviderNullableString(input["userId"]),
		"auditNodeId":       providers.ProviderNullableNumber(input["auditNodeId"]),
		"targetAuditNodeId": providers.ProviderNullableNumber(input["targetAuditNodeId"]),
		"auditFeedback":     providers.ProviderNullableString(input["feedback"]),
	})
}

func qingflowItems(result any, key string) []any {
	if list, ok := result.([]any); ok {
		return list
	}
	if object, ok := result.(map[string]any); ok {
		if list, ok := object[key].([]any); ok {
			return list
		}
	}
	return []any{}
}

func qingflowInt(value any) (int, bool) {
	if n, ok := providers.ProviderInteger(value); ok {
		return n, true
	}
	if text, ok := value.(string); ok {
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(text), "%d", &n); err == nil {
			return n, true
		}
	}
	return 0, false
}

func qingflowID(input map[string]any, key string) (string, error) {
	value, ok := input[key]
	if !ok || value == nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}
	id, ok := qingflowString(value)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string or number.", key)
	}
	return id, nil
}

func qingflowString(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, strings.TrimSpace(typed) != ""
	case float64:
		return fmt.Sprintf("%.0f", typed), true
	case int:
		return fmt.Sprint(typed), true
	default:
		return "", false
	}
}

func qingflowStatusError(status int, raw []byte) error {
	message := providers.ProviderJSONErrorMessage(raw, "errMsg", "message")
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", messageOrStatus(message, status))
	}
	return providers.ProviderStatusError(status, message)
}

func qingflowAPIError(code int, envelope map[string]any) error {
	message := providers.ProviderOptionalString(envelope, "errMsg")
	if message == "" {
		message = providers.ProviderErrorMessage(envelope)
	}
	if message == "" {
		message = fmt.Sprintf("Qingflow API error %d", code)
	}
	switch code {
	case 49301:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case 49300:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	case 40002, 40064, 40065, 40066, 40069, 40095:
		return providers.ProviderStatusError(http.StatusForbidden, message)
	default:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
}

func messageOrStatus(message string, status int) string {
	if message == "" {
		return fmt.Sprintf("Provider request failed with HTTP %d.", status)
	}
	return message
}
