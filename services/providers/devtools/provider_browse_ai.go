package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const browseAIBaseURL = "https://api.browse.ai/v2"

type browseAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBrowseAIExecutor() *browseAIExecutor {
	return &browseAIExecutor{client: http.DefaultClient, baseURL: browseAIBaseURL}
}

func (e *browseAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "browse_ai.list_robots", "browse_ai.get_robot", "browse_ai.run_robot_task",
		"browse_ai.get_robot_task", "browse_ai.list_robot_tasks", "browse_ai.update_robot_cookies":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Browse AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "browse_ai.list_robots":
		return e.listRobots(ctx, auth)
	case "browse_ai.get_robot":
		return e.getRobot(ctx, req.Input, auth)
	case "browse_ai.run_robot_task":
		return e.runRobotTask(ctx, req.Input, auth)
	case "browse_ai.get_robot_task":
		return e.getRobotTask(ctx, req.Input, auth)
	case "browse_ai.list_robot_tasks":
		return e.listRobotTasks(ctx, req.Input, auth)
	default:
		return e.updateRobotCookies(ctx, req.Input, auth)
	}
}

func (e *browseAIExecutor) listRobots(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, browseAIRequest{path: "robots"})
	if err != nil {
		return nil, err
	}
	robots, err := browseAINormalizeRobotsEnvelope(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"robots": robots}, nil
}

func (e *browseAIExecutor) getRobot(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	robotID, err := providers.ProviderInputString(input, "robotId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browseAIRequest{path: "robots/" + url.PathEscape(robotID), notFoundAsInvalidInput: true})
	if err != nil {
		return nil, err
	}
	robot, err := browseAIRequiredObjectField(payload, "robot", "robot")
	if err != nil {
		return nil, err
	}
	normalized, err := browseAINormalizeRobot(robot)
	if err != nil {
		return nil, err
	}

	return map[string]any{"robot": normalized}, nil
}

func (e *browseAIExecutor) runRobotTask(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	robotID, err := providers.ProviderInputString(input, "robotId")
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if value, ok := input["recordVideo"].(bool); ok {
		body["recordVideo"] = value
	}
	if raw, present := input["inputParameters"]; present {
		if _, ok := raw.(map[string]any); ok {
			body["inputParameters"] = browseAINormalizeInputParameters(raw)
		}
	}
	payload, err := e.request(ctx, auth, browseAIRequest{
		path:                   "robots/" + url.PathEscape(robotID) + "/tasks",
		method:                 http.MethodPost,
		body:                   body,
		notFoundAsInvalidInput: true,
	})
	if err != nil {
		return nil, err
	}
	result, err := browseAIRequiredObjectField(payload, "result", "result")
	if err != nil {
		return nil, err
	}
	task, err := browseAINormalizeTask(result)
	if err != nil {
		return nil, err
	}

	return map[string]any{"task": task}, nil
}

func (e *browseAIExecutor) getRobotTask(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	robotID, err := providers.ProviderInputString(input, "robotId")
	if err != nil {
		return nil, err
	}
	taskID, err := providers.ProviderInputString(input, "taskId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browseAIRequest{
		path:                   "robots/" + url.PathEscape(robotID) + "/tasks/" + url.PathEscape(taskID),
		notFoundAsInvalidInput: true,
	})
	if err != nil {
		return nil, err
	}
	result, err := browseAIRequiredObjectField(payload, "result", "result")
	if err != nil {
		return nil, err
	}
	task, err := browseAINormalizeTask(result)
	if err != nil {
		return nil, err
	}

	return map[string]any{"task": task}, nil
}

func (e *browseAIExecutor) listRobotTasks(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	robotID, err := providers.ProviderInputString(input, "robotId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, name := range []string{"status", "robotBulkRunId", "sort"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range []string{"page", "pageSize", "fromDate", "toDate"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
			return nil, err
		} else if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	if value, ok := input["includeRetried"].(bool); ok {
		query.Set("includeRetried", strconv.FormatBool(value))
	}

	payload, err := e.request(ctx, auth, browseAIRequest{
		path:                   "robots/" + url.PathEscape(robotID) + "/tasks",
		query:                  query,
		notFoundAsInvalidInput: true,
	})
	if err != nil {
		return nil, err
	}
	result, err := browseAIRequiredObjectField(payload, "result", "result")
	if err != nil {
		return nil, err
	}
	robotTasks, err := browseAIRequiredObjectField(result, "robotTasks", "result.robotTasks")
	if err != nil {
		return nil, err
	}
	items, err := browseAIArrayOfObjects(robotTasks["items"], "result.robotTasks.items")
	if err != nil {
		return nil, err
	}
	normalized := make([]map[string]any, 0, len(items))
	for _, item := range items {
		task, err := browseAINormalizeTask(item)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, task)
	}
	totalCount, err := browseAIRequiredInteger(robotTasks["totalCount"], "result.robotTasks.totalCount")
	if err != nil {
		return nil, err
	}
	pageNumber, err := browseAIRequiredInteger(robotTasks["pageNumber"], "result.robotTasks.pageNumber")
	if err != nil {
		return nil, err
	}
	hasMore, err := browseAIRequiredBoolean(robotTasks["hasMore"], "result.robotTasks.hasMore")
	if err != nil {
		return nil, err
	}

	return map[string]any{"tasks": map[string]any{
		"totalCount": totalCount,
		"pageNumber": pageNumber,
		"hasMore":    hasMore,
		"items":      normalized,
	}}, nil
}

func (e *browseAIExecutor) updateRobotCookies(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	robotID, err := providers.ProviderInputString(input, "robotId")
	if err != nil {
		return nil, err
	}
	cookies, err := browseAICookiesInput(input["cookies"])
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, browseAIRequest{
		path:                   "robots/" + url.PathEscape(robotID) + "/cookies",
		method:                 http.MethodPatch,
		body:                   cookies,
		notFoundAsInvalidInput: true,
	})
	if err != nil {
		return nil, err
	}
	record, err := browseAIRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}
	items, err := browseAIArrayOfObjects(record["cookies"], "cookies")
	if err != nil {
		return nil, err
	}
	normalized := make([]map[string]any, 0, len(items))
	for _, item := range items {
		cookie, err := browseAINormalizeCookie(item)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, cookie)
	}

	return map[string]any{"cookies": normalized}, nil
}

type browseAIRequest struct {
	path                   string
	query                  url.Values
	method                 string
	body                   any
	notFoundAsInvalidInput bool
}

func (e *browseAIExecutor) request(ctx context.Context, auth providers.APIKeyAuth, request browseAIRequest) (any, error) {
	target := e.baseURL + "/" + request.path
	if len(request.query) > 0 {
		target += "?" + request.query.Encode()
	}
	method := request.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"accept":        "application/json",
		"user-agent":    providers.ProviderUserAgent,
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if request.body != nil {
		call.Body = request.body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(browseAIError(status, payload, request.notFoundAsInvalidInput), auth.HeaderValue)
	}

	return payload, nil
}

func browseAIError(status int, payload any, notFoundAsInvalidInput bool) error {
	messageCode := browseAIMessageCode(payload)
	detail := browseAIErrorMessage(payload)

	switch {
	case status == http.StatusBadRequest:
		return providers.ProviderStatusError(http.StatusBadRequest, browseAIDefault(detail, "Browse AI rejected the request"))
	case status == http.StatusUnauthorized:
		return providers.ProviderStatusError(http.StatusUnauthorized, browseAIDefault(detail, "Browse AI API key is invalid or expired"))
	case status == http.StatusForbidden && messageCode == "credits_limit_reached":
		return providers.ProviderStatusError(http.StatusTooManyRequests, browseAIDefault(detail, "Browse AI credits limit reached"))
	case status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusForbidden, browseAIDefault(detail, "Browse AI rejected the request"))
	case status == http.StatusNotFound && notFoundAsInvalidInput:
		return providers.ProviderStatusError(http.StatusBadRequest, browseAIDefault(detail, "Browse AI resource not found"))
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, browseAIDefault(detail, "Browse AI rate limit reached"))
	case status == http.StatusServiceUnavailable && messageCode == "robot_under_maintenance":
		return providers.ProviderStatusError(http.StatusServiceUnavailable, browseAIDefault(detail, "Browse AI robot is under maintenance"))
	case status >= 500:
		return providers.ProviderStatusError(http.StatusBadGateway, browseAIDefault(detail, fmt.Sprintf("Browse AI request failed with status %d", status)))
	default:
		return providers.ProviderStatusError(status, browseAIDefault(detail, fmt.Sprintf("Browse AI request failed with status %d", status)))
	}
}

func browseAIDefault(value, fallback string) string {
	if value != "" {
		return value
	}

	return fallback
}

func browseAIMessageCode(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	value, _ := record["messageCode"].(string)

	return value
}

func browseAIErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"errorMessage", "message", "error", "userFriendlyError"} {
		if value, ok := record[name].(string); ok && value != "" {
			return value
		}
	}
	if code, ok := record["messageCode"].(string); ok && code != "" {
		return "Browse AI returned " + code
	}

	return ""
}

func browseAINormalizeRobotsEnvelope(payload any) (map[string]any, error) {
	root, err := browseAIRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}
	robots, err := browseAIRequiredObjectField(root, "robots", "robots")
	if err != nil {
		return nil, err
	}
	items, err := browseAIArrayOfObjects(robots["items"], "robots.items")
	if err != nil {
		return nil, err
	}
	normalized := make([]map[string]any, 0, len(items))
	for _, item := range items {
		robot, err := browseAINormalizeRobot(item)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, robot)
	}
	totalCount, err := browseAIRequiredInteger(robots["totalCount"], "robots.totalCount")
	if err != nil {
		return nil, err
	}

	return map[string]any{"totalCount": totalCount, "items": normalized}, nil
}

func browseAINormalizeRobot(payload map[string]any) (map[string]any, error) {
	id, err := browseAIRequiredResponseString(payload["id"], "robot.id")
	if err != nil {
		return nil, err
	}
	createdAt, err := browseAIRequiredInteger(payload["createdAt"], "robot.createdAt")
	if err != nil {
		return nil, err
	}
	inputParameters := []map[string]any{}
	if items, ok := payload["inputParameters"].([]any); ok {
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			parameter, err := browseAINormalizeRobotInputParameter(record)
			if err != nil {
				continue
			}
			inputParameters = append(inputParameters, parameter)
		}
	}

	robot := map[string]any{"id": id, "createdAt": createdAt, "inputParameters": inputParameters}
	if name, ok := browseAIOptionalString(payload["name"]); ok {
		robot["name"] = name
	}

	return robot, nil
}

func browseAINormalizeRobotInputParameter(payload map[string]any) (map[string]any, error) {
	options := []map[string]any{}
	if items, ok := payload["options"].([]any); ok {
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			label, labelErr := browseAIRequiredResponseString(record["label"], "robot.inputParameters.options.label")
			value, valueErr := browseAIRequiredResponseString(record["value"], "robot.inputParameters.options.value")
			if labelErr != nil || valueErr != nil {
				continue
			}
			options = append(options, map[string]any{"label": label, "value": value})
		}
	}

	parameterType, err := browseAIRequiredResponseString(payload["type"], "robot.inputParameters.type")
	if err != nil {
		return nil, err
	}
	name, err := browseAIRequiredResponseString(payload["name"], "robot.inputParameters.name")
	if err != nil {
		return nil, err
	}
	label, err := browseAIRequiredResponseString(payload["label"], "robot.inputParameters.label")
	if err != nil {
		return nil, err
	}
	required, _ := payload["required"].(bool)
	parameter := map[string]any{"type": parameterType, "name": name, "label": label, "required": required}
	if value, ok := payload["encrypted"].(bool); ok {
		parameter["encrypted"] = value
	}
	for _, field := range []string{"defaultValue", "value"} {
		if value, ok := browseAINormalizeInputParameterValue(payload[field]); ok {
			parameter[field] = value
		}
	}
	for _, field := range []string{"min", "max"} {
		if value, ok := payload[field].(float64); ok {
			parameter[field] = value
		}
	}
	if len(options) > 0 {
		parameter["options"] = options
	}

	return parameter, nil
}

func browseAINormalizeTask(payload map[string]any) (map[string]any, error) {
	id, err := browseAIRequiredResponseString(payload["id"], "task.id")
	if err != nil {
		return nil, err
	}
	robotID, err := browseAIRequiredResponseString(payload["robotId"], "task.robotId")
	if err != nil {
		return nil, err
	}
	status, err := browseAINormalizeTaskStatus(payload["status"])
	if err != nil {
		return nil, err
	}
	createdAt, err := browseAIRequiredInteger(payload["createdAt"], "task.createdAt")
	if err != nil {
		return nil, err
	}
	task := map[string]any{
		"id":                  id,
		"inputParameters":     browseAINormalizeInputParameters(payload["inputParameters"]),
		"robotId":             robotID,
		"status":              status,
		"createdAt":           createdAt,
		"capturedTexts":       browseAINormalizeCapturedTexts(payload["capturedTexts"]),
		"capturedScreenshots": browseAINormalizeCapturedScreenshots(payload["capturedScreenshots"]),
		"capturedLists":       browseAINormalizeCapturedLists(payload["capturedLists"]),
	}
	for _, field := range []string{"runByUserId", "robotBulkRunId", "runByTaskMonitorId", "userFriendlyError", "videoUrl", "retriedOriginalTaskId", "retriedByTaskId", "capturedDataTemporaryUrl"} {
		browseAIAssignNullableString(task, payload, field)
	}
	for _, field := range []string{"startedAt", "finishedAt", "videoRemovedAt"} {
		browseAIAssignNullableInteger(task, payload, field)
	}
	for _, field := range []string{"runByAPI", "triedRecordingVideo"} {
		if value, ok := payload[field].(bool); ok {
			task[field] = value
		}
	}

	return task, nil
}

func browseAINormalizeCapturedTexts(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	normalized := make(map[string]any, len(record))
	for key, child := range record {
		if child == nil {
			normalized[key] = nil
			continue
		}
		normalized[key] = browseAIStringValue(child)
	}

	return normalized
}

func browseAINormalizeCapturedScreenshots(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	normalized := map[string]any{}
	for key, child := range record {
		screenshot, ok := child.(map[string]any)
		if !ok {
			continue
		}
		id, idOK := browseAIOptionalString(screenshot["id"])
		src, srcOK := browseAIOptionalString(screenshot["src"])
		if !idOK || !srcOK {
			continue
		}
		item := map[string]any{"id": id, "src": src}
		for _, field := range []string{"name", "full", "comparedToScreenshotId", "diffImageSrc"} {
			browseAIAssignNullableString(item, screenshot, field)
		}
		for _, field := range []string{"width", "height", "x", "y", "deviceScaleFactor", "changePercentage", "diffThreshold"} {
			if number, ok := screenshot[field].(float64); ok {
				item[field] = number
			}
		}
		browseAIAssignNullableInteger(item, screenshot, "fileRemovedAt")
		normalized[key] = item
	}

	return normalized
}

func browseAINormalizeCapturedLists(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	normalized := make(map[string]any, len(record))
	for key, child := range record {
		items, ok := child.([]any)
		if !ok {
			normalized[key] = []map[string]any{}
			continue
		}
		rows := make([]map[string]any, 0, len(items))
		for _, item := range items {
			rows = append(rows, browseAINormalizeCapturedTexts(item))
		}
		normalized[key] = rows
	}

	return normalized
}

func browseAICookiesInput(value any) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "cookies must be an array")
	}
	cookies := make([]map[string]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "cookies[%d] must be an object", index)
		}
		name, err := browseAIRequiredInputString(record["name"], fmt.Sprintf("cookies[%d].name", index))
		if err != nil {
			return nil, err
		}
		cookie := map[string]any{"name": name, "value": browseAIStringValue(record["value"])}
		for _, field := range []string{"domain", "path"} {
			if text, ok := browseAIOptionalString(record[field]); ok {
				cookie[field] = text
			}
		}
		if number, ok := browseAIInteger(record["expirationDate"]); ok {
			cookie["expirationDate"] = number
		}
		for _, field := range []string{"secure", "httpOnly", "hostOnly"} {
			if flag, ok := record[field].(bool); ok {
				cookie[field] = flag
			}
		}
		cookies = append(cookies, cookie)
	}

	return cookies, nil
}

func browseAINormalizeCookie(payload map[string]any) (map[string]any, error) {
	name, err := browseAIRequiredResponseString(payload["name"], "cookies.name")
	if err != nil {
		return nil, err
	}
	cookie := map[string]any{"name": name, "value": browseAIStringValue(payload["value"])}
	for _, field := range []string{"domain", "path"} {
		if text, ok := browseAIOptionalString(payload[field]); ok {
			cookie[field] = text
		}
	}
	if number, ok := browseAIInteger(payload["expirationDate"]); ok {
		cookie["expirationDate"] = number
	}
	for _, field := range []string{"secure", "httpOnly", "hostOnly"} {
		if flag, ok := payload[field].(bool); ok {
			cookie[field] = flag
		}
	}

	return cookie, nil
}

func browseAINormalizeInputParameters(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	normalized := map[string]any{}
	for key, child := range record {
		if parameter, ok := browseAINormalizeInputParameterValue(child); ok {
			normalized[key] = parameter
		}
	}

	return normalized
}

func browseAINormalizeInputParameterValue(value any) (any, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return typed, true
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			items = append(items, text)
		}
		return items, true
	}

	return nil, false
}

func browseAINormalizeTaskStatus(value any) (string, error) {
	status, err := browseAIRequiredResponseString(value, "task.status")
	if err != nil {
		return "", err
	}
	switch status {
	case "running":
		return "in-progress", nil
	case "success":
		return "successful", nil
	case "error":
		return "failed", nil
	default:
		return status, nil
	}
}

func browseAIRequiredObject(value any, path string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", path)
	}

	return record, nil
}

func browseAIRequiredObjectField(payload any, field, path string) (map[string]any, error) {
	record, err := browseAIRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}

	return browseAIRequiredObject(record[field], path)
}

func browseAIArrayOfObjects(value any, path string) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", path)
	}
	records := make([]map[string]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s[%d] must be an object", path, index)
		}
		records = append(records, record)
	}

	return records, nil
}

func browseAIRequiredInputString(value any, fieldName string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string", fieldName)
	}

	return text, nil
}

func browseAIRequiredResponseString(value any, fieldName string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s must be a non-empty string", fieldName)
	}

	return text, nil
}

func browseAIRequiredInteger(value any, fieldName string) (int64, error) {
	number, ok := browseAIInteger(value)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s must be an integer", fieldName)
	}

	return number, nil
}

func browseAIRequiredBoolean(value any, fieldName string) (bool, error) {
	flag, ok := value.(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrProviderRequest, "%s must be a boolean", fieldName)
	}

	return flag, nil
}

func browseAIInteger(value any) (int64, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return 0, false
	}

	return int64(number), true
}

func browseAIOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}

	return text, true
}

func browseAIStringValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return fmt.Sprint(typed)
	}
}

func browseAIAssignNullableString(target, record map[string]any, field string) {
	value, present := record[field]
	if !present {
		return
	}
	if value == nil {
		target[field] = nil
		return
	}
	if text, ok := browseAIOptionalString(value); ok {
		target[field] = text
	}
}

func browseAIAssignNullableInteger(target, record map[string]any, field string) {
	value, present := record[field]
	if !present {
		return
	}
	if value == nil {
		target[field] = nil
		return
	}
	if number, ok := browseAIInteger(value); ok {
		target[field] = number
	}
}
