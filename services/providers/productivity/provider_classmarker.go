package productivity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const classmarkerBaseURL = "https://api.classmarker.com"

type classmarkerExecutor struct {
	client  *http.Client
	baseURL string
	now     func() time.Time
}

func NewClassmarkerExecutor() *classmarkerExecutor {
	return &classmarkerExecutor{client: http.DefaultClient, baseURL: classmarkerBaseURL, now: time.Now}
}

func (e *classmarkerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ClassMarker", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	apiSecret, err := classmarkerAPISecret(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "classmarker.list_groups_links_and_tests":
		body, err := e.request(ctx, auth.QueryValue, apiSecret, "/v1.json", nil)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return classmarkerGroupLinkCatalog(body)
	case "classmarker.list_recent_group_results":
		return e.recentResults(ctx, auth.QueryValue, secret, apiSecret, "/v1/groups/recent_results.json", req.Input)
	case "classmarker.list_recent_link_results":
		return e.recentResults(ctx, auth.QueryValue, secret, apiSecret, "/v1/links/recent_results.json", req.Input)
	case "classmarker.list_recent_results_for_group_test":
		groupID, err := classmarkerInputPositiveInt(req.Input, "groupId")
		if err != nil {
			return nil, err
		}
		testID, err := classmarkerInputPositiveInt(req.Input, "testId")
		if err != nil {
			return nil, err
		}
		return e.recentResults(ctx, auth.QueryValue, secret, apiSecret, "/v1/groups/"+strconv.Itoa(groupID)+"/tests/"+strconv.Itoa(testID)+"/recent_results.json", req.Input)
	case "classmarker.list_recent_results_for_link_test":
		linkID, err := classmarkerInputPositiveInt(req.Input, "linkId")
		if err != nil {
			return nil, err
		}
		testID, err := classmarkerInputPositiveInt(req.Input, "testId")
		if err != nil {
			return nil, err
		}
		return e.recentResults(ctx, auth.QueryValue, secret, apiSecret, "/v1/links/"+strconv.Itoa(linkID)+"/tests/"+strconv.Itoa(testID)+"/recent_results.json", req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *classmarkerExecutor) recentResults(ctx context.Context, apiKey, secret, apiSecret, path string, input map[string]any) (any, error) {
	finishedAfter, err := classmarkerInputPositiveInt(input, "finishedAfterTimestamp")
	if err != nil {
		return nil, err
	}
	limit, err := classmarkerInputPositiveInt(input, "limit")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("finishedAfterTimestamp", strconv.Itoa(finishedAfter))
	query.Set("limit", strconv.Itoa(limit))
	body, err := e.request(ctx, apiKey, apiSecret, path, query)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return classmarkerRecentResults(body)
}

func (e *classmarkerExecutor) request(ctx context.Context, apiKey, apiSecret, path string, query url.Values) (map[string]any, error) {
	if query == nil {
		query = url.Values{}
	}
	timestamp := e.now().Unix()
	signature := classmarkerSignature(apiKey, apiSecret, timestamp)
	query.Set("api_key", apiKey)
	query.Set("signature", signature)
	query.Set("timestamp", strconv.FormatInt(timestamp, 10))

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, signature)
	}
	body, err := providers.ProviderJSONObject(raw, "ClassMarker response")
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || body["status"] == "error" {
		return nil, classmarkerError(status, body)
	}

	return body, nil
}

func classmarkerSignature(apiKey, apiSecret string, timestamp int64) string {
	sum := sha256.Sum256([]byte(apiKey + apiSecret + strconv.FormatInt(timestamp, 10)))

	return hex.EncodeToString(sum[:])
}

func classmarkerAPISecret(credentials string) (string, error) {
	var credential struct {
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ClassMarker Connection credential must be JSON.")
	}
	secret := strings.TrimSpace(credential.APISecret)
	if secret == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ClassMarker Connection credential needs an apiSecret.")
	}

	return secret, nil
}

func classmarkerInputPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func classmarkerError(status int, payload map[string]any) error {
	code := classmarkerErrorCode(payload)
	message := classmarkerErrorMessage(payload, code)
	switch code {
	case "apiKeyAuthFail", "apiKeyInactive", "noApiKeyExists", "accountNotUpgraded":
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case "rateLimitExceeded":
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case "timeStampOutOfRange":
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	if status < 400 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}

func classmarkerErrorCode(payload map[string]any) string {
	if errorRecord, ok := payload["error"].(map[string]any); ok {
		for _, field := range []string{"error_code", "code"} {
			if code, ok := errorRecord[field].(string); ok && strings.TrimSpace(code) != "" {
				return strings.TrimSpace(code)
			}
		}
	}
	for key, value := range payload {
		switch key {
		case "status", "message", "request_path", "server_timestamp", "finished_after_timestamp_used", "next_request_after":
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return key
		}
	}

	return "classmarker_error"
}

func classmarkerErrorMessage(payload map[string]any, code string) string {
	if errorRecord, ok := payload["error"].(map[string]any); ok {
		for _, field := range []string{"error_message", "message"} {
			if message, ok := errorRecord[field].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if message, ok := payload[code].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return "ClassMarker request failed"
}

func classmarkerGroupLinkCatalog(payload map[string]any) (map[string]any, error) {
	groups, err := classmarkerRecordArray(payload["groups"], "groups")
	if err != nil {
		return nil, err
	}
	links, err := classmarkerRecordArray(payload["links"], "links")
	if err != nil {
		return nil, err
	}
	normalizedGroups := make([]any, 0, len(groups))
	for _, item := range groups {
		raw, err := classmarkerObject(item["group"], "group")
		if err != nil {
			return nil, err
		}
		group, err := classmarkerGroup(raw)
		if err != nil {
			return nil, err
		}
		normalizedGroups = append(normalizedGroups, group)
	}
	normalizedLinks := make([]any, 0, len(links))
	for _, item := range links {
		raw, err := classmarkerObject(item["link"], "link")
		if err != nil {
			return nil, err
		}
		link, err := classmarkerLink(raw)
		if err != nil {
			return nil, err
		}
		normalizedLinks = append(normalizedLinks, link)
	}
	requestPath, err := classmarkerString(payload["request_path"], "request_path")
	if err != nil {
		return nil, err
	}
	serverTimestamp, err := classmarkerPositiveInteger(payload["server_timestamp"], "server_timestamp")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"requestPath":     requestPath,
		"serverTimestamp": serverTimestamp,
		"groups":          normalizedGroups,
		"links":           normalizedLinks,
	}, nil
}

func classmarkerRecentResults(payload map[string]any) (map[string]any, error) {
	requestPath, err := classmarkerString(payload["request_path"], "request_path")
	if err != nil {
		return nil, err
	}
	serverTimestamp, err := classmarkerPositiveInteger(payload["server_timestamp"], "server_timestamp")
	if err != nil {
		return nil, err
	}
	groups, err := classmarkerRecordArray(payload["groups"], "groups")
	if err != nil {
		return nil, err
	}
	tests, err := classmarkerRecordArray(payload["tests"], "tests")
	if err != nil {
		return nil, err
	}
	results, err := classmarkerRecordArray(payload["results"], "results")
	if err != nil {
		return nil, err
	}
	normalizedGroups := make([]any, 0, len(groups))
	for _, item := range groups {
		raw, err := classmarkerObject(item["group"], "group")
		if err != nil {
			return nil, err
		}
		groupID, err := classmarkerPositiveInteger(raw["group_id"], "group_id")
		if err != nil {
			return nil, err
		}
		groupName, err := classmarkerString(raw["group_name"], "group_name")
		if err != nil {
			return nil, err
		}
		normalizedGroups = append(normalizedGroups, map[string]any{"groupId": groupID, "groupName": groupName, "raw": raw})
	}
	normalizedTests := make([]any, 0, len(tests))
	for _, item := range tests {
		raw, err := classmarkerObject(item["test"], "test")
		if err != nil {
			return nil, err
		}
		testID, err := classmarkerPositiveInteger(raw["test_id"], "test_id")
		if err != nil {
			return nil, err
		}
		testName, err := classmarkerString(raw["test_name"], "test_name")
		if err != nil {
			return nil, err
		}
		normalizedTests = append(normalizedTests, map[string]any{"testId": testID, "testName": testName, "raw": raw})
	}
	normalizedResults := make([]any, 0, len(results))
	for _, item := range results {
		raw, err := classmarkerObject(item["result"], "result")
		if err != nil {
			return nil, err
		}
		result, err := classmarkerResult(raw)
		if err != nil {
			return nil, err
		}
		normalizedResults = append(normalizedResults, result)
	}
	finishedAfterTimestampUsed, finishedAfterTimestampUsedOK := classmarkerOptionalInteger(payload["finished_after_timestamp_used"])
	numResultsAvailable, numResultsAvailableOK := classmarkerOptionalInteger(payload["num_results_available"])
	numResultsReturned, numResultsReturnedOK := classmarkerOptionalInteger(payload["num_results_returned"])
	nextFinishedAfterTimestamp, nextFinishedAfterTimestampOK := classmarkerOptionalInteger(payload["next_finished_after_timestamp"])
	moreResultsExist, moreResultsExistOK := payload["more_results_exist"].(bool)

	return map[string]any{
		"requestPath":                requestPath,
		"serverTimestamp":            serverTimestamp,
		"finishedAfterTimestampUsed": classmarkerNullableInt(finishedAfterTimestampUsed, finishedAfterTimestampUsedOK),
		"groups":                     normalizedGroups,
		"tests":                      normalizedTests,
		"results":                    normalizedResults,
		"numResultsAvailable":        classmarkerNullableInt(numResultsAvailable, numResultsAvailableOK),
		"numResultsReturned":         classmarkerNullableInt(numResultsReturned, numResultsReturnedOK),
		"moreResultsExist":           classmarkerNullableBool(moreResultsExist, moreResultsExistOK),
		"nextFinishedAfterTimestamp": classmarkerNullableInt(nextFinishedAfterTimestamp, nextFinishedAfterTimestampOK),
	}, nil
}

func classmarkerGroup(raw map[string]any) (map[string]any, error) {
	groupID, err := classmarkerPositiveInteger(raw["group_id"], "group_id")
	if err != nil {
		return nil, err
	}
	groupName, err := classmarkerString(raw["group_name"], "group_name")
	if err != nil {
		return nil, err
	}
	assigned, err := classmarkerAssignedTests(raw["assigned_tests"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"groupId": groupID, "groupName": groupName, "assignedTests": assigned, "raw": raw}, nil
}

func classmarkerLink(raw map[string]any) (map[string]any, error) {
	linkID, err := classmarkerPositiveInteger(raw["link_id"], "link_id")
	if err != nil {
		return nil, err
	}
	accessListID, accessListIDOK := classmarkerOptionalInteger(raw["access_list_id"])
	assigned, err := classmarkerAssignedTests(raw["assigned_tests"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"linkId":        linkID,
		"linkName":      classmarkerNullableString(raw["link_name"]),
		"linkUrlId":     classmarkerNullableString(raw["link_url_id"]),
		"quizId":        classmarkerNullableString(raw["quiz_id"]),
		"accessListId":  classmarkerNullableInt(accessListID, accessListIDOK),
		"assignedTests": assigned,
		"raw":           raw,
	}, nil
}

func classmarkerAssignedTests(value any) ([]any, error) {
	items, err := classmarkerRecordArray(value, "assigned_tests")
	if err != nil {
		return nil, err
	}
	output := make([]any, 0, len(items))
	for _, item := range items {
		raw, err := classmarkerObject(item["test"], "test")
		if err != nil {
			return nil, err
		}
		testID, err := classmarkerPositiveInteger(raw["test_id"], "test_id")
		if err != nil {
			return nil, err
		}
		testName, err := classmarkerString(raw["test_name"], "test_name")
		if err != nil {
			return nil, err
		}
		output = append(output, map[string]any{"testId": testID, "testName": testName, "raw": raw})
	}

	return output, nil
}

func classmarkerResult(raw map[string]any) (map[string]any, error) {
	testID, err := classmarkerPositiveInteger(raw["test_id"], "test_id")
	if err != nil {
		return nil, err
	}
	monitorEvents, err := classmarkerMonitorEvents(raw["monitor_events"])
	if err != nil {
		return nil, err
	}
	userID, userIDOK := classmarkerOptionalInteger(raw["user_id"])
	groupID, groupIDOK := classmarkerOptionalInteger(raw["group_id"])
	linkID, linkIDOK := classmarkerOptionalInteger(raw["link_id"])
	percentage, percentageOK := classmarkerOptionalNumber(raw["percentage"])
	pointsScored, pointsScoredOK := classmarkerOptionalNumber(raw["points_scored"])
	pointsAvailable, pointsAvailableOK := classmarkerOptionalNumber(raw["points_available"])
	timeStarted, timeStartedOK := classmarkerOptionalInteger(raw["time_started"])
	timeFinished, timeFinishedOK := classmarkerOptionalInteger(raw["time_finished"])
	percentagePassmark, percentagePassmarkOK := classmarkerOptionalNumber(raw["percentage_passmark"])
	passed, passedOK := raw["passed"].(bool)
	giveCertificateOnlyWhenPassed, giveCertificateOnlyWhenPassedOK := raw["give_certificate_only_when_passed"].(bool)

	return map[string]any{
		"userId":                        classmarkerNullableInt(userID, userIDOK),
		"firstName":                     classmarkerNullableString(raw["first"]),
		"lastName":                      classmarkerNullableString(raw["last"]),
		"email":                         classmarkerNullableString(raw["email"]),
		"testId":                        testID,
		"groupId":                       classmarkerNullableInt(groupID, groupIDOK),
		"linkId":                        classmarkerNullableInt(linkID, linkIDOK),
		"percentage":                    classmarkerNullableNumber(percentage, percentageOK),
		"pointsScored":                  classmarkerNullableNumber(pointsScored, pointsScoredOK),
		"pointsAvailable":               classmarkerNullableNumber(pointsAvailable, pointsAvailableOK),
		"timeStarted":                   classmarkerNullableInt(timeStarted, timeStartedOK),
		"timeFinished":                  classmarkerNullableInt(timeFinished, timeFinishedOK),
		"status":                        classmarkerNullableString(raw["status"]),
		"duration":                      classmarkerNullableString(raw["duration"]),
		"percentagePassmark":            classmarkerNullableNumber(percentagePassmark, percentagePassmarkOK),
		"passed":                        classmarkerNullableBool(passed, passedOK),
		"requiresGrading":               classmarkerNullableString(raw["requires_grading"]),
		"giveCertificateOnlyWhenPassed": classmarkerNullableBool(giveCertificateOnlyWhenPassed, giveCertificateOnlyWhenPassedOK),
		"certificateUrl":                classmarkerNullableString(raw["certificate_url"]),
		"certificateSerial":             classmarkerNullableString(raw["certificate_serial"]),
		"viewResultsUrl":                classmarkerNullableString(raw["view_results_url"]),
		"testType":                      classmarkerNullableString(raw["test_type"]),
		"accessCode":                    classmarkerNullableString(raw["access_code"]),
		"cmUserId":                      classmarkerNullableString(raw["cm_user_id"]),
		"ipAddress":                     classmarkerNullableString(raw["ip_address"]),
		"extraInfo":                     classmarkerNullableString(raw["extra_info"]),
		"extraInfo2":                    classmarkerNullableString(raw["extra_info2"]),
		"extraInfo3":                    classmarkerNullableString(raw["extra_info3"]),
		"extraInfo4":                    classmarkerNullableString(raw["extra_info4"]),
		"extraInfo5":                    classmarkerNullableString(raw["extra_info5"]),
		"monitorEvents":                 monitorEvents,
		"raw":                           raw,
	}, nil
}

func classmarkerMonitorEvents(value any) (any, error) {
	raw, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	events, err := classmarkerRecordArray(raw["events"], "monitor_events.events")
	if err != nil {
		return nil, err
	}
	normalizedEvents := make([]any, 0, len(events))
	for _, event := range events {
		timestamp, err := classmarkerPositiveInteger(event["timestamp"], "timestamp")
		if err != nil {
			return nil, err
		}
		name, err := classmarkerString(event["event"], "event")
		if err != nil {
			return nil, err
		}
		secondsAway, err := classmarkerNonNegativeInteger(event["seconds_away"], "seconds_away")
		if err != nil {
			return nil, err
		}
		normalizedEvents = append(normalizedEvents, map[string]any{"timestamp": timestamp, "event": name, "secondsAway": secondsAway})
	}
	totalEventCount, totalEventCountOK := classmarkerOptionalInteger(raw["total_event_count"])
	totalSecondsAway, totalSecondsAwayOK := classmarkerOptionalInteger(raw["total_seconds_away"])

	return map[string]any{
		"browserMonitoring": classmarkerNullableString(raw["browser_monitoring"]),
		"cameraMonitoring":  classmarkerNullableString(raw["camera_monitoring"]),
		"totalEventCount":   classmarkerNullableInt(totalEventCount, totalEventCountOK),
		"totalSecondsAway":  classmarkerNullableInt(totalSecondsAway, totalSecondsAwayOK),
		"events":            normalizedEvents,
		"raw":               raw,
	}, nil
}

func classmarkerRecordArray(value any, field string) ([]map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClassMarker %s is not an array.", field)
	}
	output := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, err := classmarkerObject(item, field)
		if err != nil {
			return nil, err
		}
		output = append(output, record)
	}

	return output, nil
}

func classmarkerObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClassMarker %s must be an object.", field)
	}

	return record, nil
}

func classmarkerString(value any, field string) (string, error) {
	text, ok := classmarkerOptionalString(value)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "ClassMarker %s is missing.", field)
	}

	return text, nil
}

func classmarkerOptionalString(value any) (string, bool) {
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

func classmarkerPositiveInteger(value any, field string) (int, error) {
	parsed, ok := classmarkerOptionalInteger(value)
	if !ok || parsed <= 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "ClassMarker %s must be a positive integer.", field)
	}

	return parsed, nil
}

func classmarkerNonNegativeInteger(value any, field string) (int, error) {
	parsed, ok := classmarkerOptionalInteger(value)
	if !ok || parsed < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "ClassMarker %s must be a non-negative integer.", field)
	}

	return parsed, nil
}

func classmarkerOptionalInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	case int:
		return typed, true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func classmarkerOptionalNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func classmarkerNullableString(value any) any {
	text, ok := classmarkerOptionalString(value)
	if !ok {
		return nil
	}

	return text
}

func classmarkerNullableInt(value int, ok bool) any {
	if !ok {
		return nil
	}

	return value
}

func classmarkerNullableNumber(value float64, ok bool) any {
	if !ok {
		return nil
	}

	return value
}

func classmarkerNullableBool(value, ok bool) any {
	if !ok {
		return nil
	}

	return value
}
