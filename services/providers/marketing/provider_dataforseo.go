package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dataForSeoAPIBaseURL = "https://api.dataforseo.com/v3"

type dataForSeoCredential struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// dataForSeoExecutor implements the DataForSEO SERP, Labs, Keywords Data,
// Merchant, and Backlinks actions, the user_data identity query, and the proxy.
type dataForSeoExecutor struct {
	client *http.Client
	apiURL string
}

func NewDataForSeoExecutor() *dataForSeoExecutor {
	return &dataForSeoExecutor{client: http.DefaultClient, apiURL: dataForSeoAPIBaseURL}
}

func (e *dataForSeoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readDataForSeoCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "dataforseo.get_user_data":
		userData, err := e.requestUserData(ctx, credential, false)
		if err != nil {
			return nil, err
		}
		return userData, nil
	case "dataforseo.submit_amazon_products_task":
		body, err := dataForSeoAmazonProductsBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.asyncTaskResults(ctx, credential, "/merchant/amazon/products/task_post", []any{body}, nil)
	case "dataforseo.get_amazon_products_task", "dataforseo.get_amazon_asins_task", "dataforseo.get_amazon_sellers_task":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		kind := map[string]string{
			"dataforseo.get_amazon_products_task": "products",
			"dataforseo.get_amazon_asins_task":    "asin",
			"dataforseo.get_amazon_sellers_task":  "sellers",
		}[req.ActionID]
		return e.asyncTaskResults(ctx, credential, "/merchant/amazon/"+kind+"/task_get/advanced/"+url.PathEscape(id), nil, nil)
	case "dataforseo.submit_amazon_asins_task", "dataforseo.submit_amazon_sellers_task":
		body, err := dataForSeoAmazonIdentifierBody(req.Input)
		if err != nil {
			return nil, err
		}
		kind := "asin"
		if req.ActionID == "dataforseo.submit_amazon_sellers_task" {
			kind = "sellers"
		}
		return e.asyncTaskResults(ctx, credential, "/merchant/amazon/"+kind+"/task_post", []any{body}, nil)
	case "dataforseo.list_amazon_tasks_ready":
		return e.asyncTaskResults(ctx, credential, "/merchant/tasks_ready", nil, dataForSeoSupportedAmazonReadyTask)
	case "dataforseo.google_organic_live_advanced":
		body, err := dataForSeoGoogleOrganicBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/serp/google/organic/live/advanced", []any{body})
	case "dataforseo.google_ads_search_volume_live":
		body, err := dataForSeoGoogleAdsSearchVolumeBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/keywords_data/google_ads/search_volume/live", []any{body})
	case "dataforseo.google_keyword_suggestions_live":
		body, err := dataForSeoKeywordSuggestionsBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/dataforseo_labs/google/keyword_suggestions/live", []any{body})
	case "dataforseo.google_keyword_overview_live":
		body, err := dataForSeoBody(req.Input, dataForSeoBodyOptions{
			requiredStringArrays: [][2]string{{"keywords", "keywords"}},
			location:             true,
			booleanFields:        [][2]string{{"includeSerpInfo", "include_serp_info"}, {"includeClickstreamData", "include_clickstream_data"}},
			stringFields:         [][2]string{{"tag", "tag"}},
		})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/dataforseo_labs/google/keyword_overview/live", []any{body})
	case "dataforseo.google_keyword_ideas_live":
		body, err := dataForSeoBody(req.Input, dataForSeoBodyOptions{
			requiredStringArrays: [][2]string{{"keywords", "keywords"}},
			location:             true,
			booleanFields: [][2]string{
				{"closelyVariants", "closely_variants"}, {"ignoreSynonyms", "ignore_synonyms"},
				{"includeSerpInfo", "include_serp_info"}, {"includeClickstreamData", "include_clickstream_data"},
			},
			stringFields: [][2]string{{"offsetToken", "offset_token"}},
			list:         true,
		})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/dataforseo_labs/google/keyword_ideas/live", []any{body})
	case "dataforseo.google_keywords_for_site_live":
		body, err := dataForSeoBody(req.Input, dataForSeoBodyOptions{
			requiredStrings: [][2]string{{"target", "target"}},
			location:        true,
			booleanFields: [][2]string{
				{"includeSerpInfo", "include_serp_info"}, {"includeSubdomains", "include_subdomains"},
				{"includeClickstreamData", "include_clickstream_data"},
			},
			stringFields: [][2]string{{"offsetToken", "offset_token"}},
			list:         true,
		})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/dataforseo_labs/google/keywords_for_site/live", []any{body})
	case "dataforseo.google_serp_competitors_live":
		body, err := dataForSeoBody(req.Input, dataForSeoBodyOptions{
			requiredStringArrays: [][2]string{{"keywords", "keywords"}},
			locationFields:       true,
			booleanFields:        [][2]string{{"includeSubdomains", "include_subdomains"}},
			stringArrayFields:    [][2]string{{"itemTypes", "item_types"}},
			list:                 true,
		})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/dataforseo_labs/google/serp_competitors/live", []any{body})
	case "dataforseo.google_domain_rank_overview_live":
		body, err := dataForSeoBody(req.Input, dataForSeoBodyOptions{
			requiredStrings: [][2]string{{"target", "target"}},
			location:        true,
			booleanFields:   [][2]string{{"ignoreSynonyms", "ignore_synonyms"}},
			integerFields:   [][2]string{{"limit", "limit"}, {"offset", "offset"}},
			stringFields:    [][2]string{{"tag", "tag"}},
		})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/dataforseo_labs/google/domain_rank_overview/live", []any{body})
	case "dataforseo.google_relevant_pages_live":
		body, err := dataForSeoBody(req.Input, dataForSeoBodyOptions{
			requiredStrings: [][2]string{{"target", "target"}},
			booleanFields: [][2]string{
				{"ignoreSynonyms", "ignore_synonyms"}, {"includeClickstreamData", "include_clickstream_data"},
			},
			stringFields:      [][2]string{{"historicalSerpMode", "historical_serp_mode"}},
			stringArrayFields: [][2]string{{"itemTypes", "item_types"}},
			list:              true,
		})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/dataforseo_labs/google/relevant_pages/live", []any{body})
	case "dataforseo.backlinks_summary_live":
		body, err := dataForSeoBacklinksBody(req.Input, dataForSeoBacklinksOptions{aggregate: true})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/backlinks/summary/live", []any{body})
	case "dataforseo.backlinks_list_live":
		body, err := dataForSeoBacklinksBody(req.Input, dataForSeoBacklinksOptions{
			stringFields: [][2]string{{"mode", "mode"}, {"searchAfterToken", "search_after_token"}},
			objectFields: [][2]string{{"customMode", "custom_mode"}},
			list:         true,
		})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/backlinks/backlinks/live", []any{body})
	case "dataforseo.backlinks_referring_domains_live":
		body, err := dataForSeoBacklinksBody(req.Input, dataForSeoBacklinksOptions{aggregate: true, list: true})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/backlinks/referring_domains/live", []any{body})
	case "dataforseo.backlinks_anchors_live":
		body, err := dataForSeoBacklinksBody(req.Input, dataForSeoBacklinksOptions{aggregate: true, list: true})
		if err != nil {
			return nil, err
		}
		return e.taskResults(ctx, credential, "/backlinks/anchors/live", []any{body})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads user_data and reports the DataForSEO login.
func (e *dataForSeoExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readDataForSeoCredential(credential)
	if err != nil {
		return "", err
	}
	userData, err := e.requestUserData(ctx, parsed, true)
	if err != nil {
		return "", err
	}
	if login, ok := userData["login"].(string); ok && login != "" {
		return login, nil
	}

	return parsed.Login, nil
}

func readDataForSeoCredential(credentials string) (dataForSeoCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return dataForSeoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The DataForSEO Connection credential is required.")
	}
	var credential dataForSeoCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return dataForSeoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The DataForSEO Connection credential must be a JSON object.")
	}
	credential.Login = strings.TrimSpace(credential.Login)
	if credential.Login == "" || credential.Password == "" {
		return dataForSeoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The DataForSEO Connection credential needs login and password.")
	}

	return credential, nil
}

func (e *dataForSeoExecutor) requestUserData(ctx context.Context, credential dataForSeoCredential, validate bool) (map[string]any, error) {
	envelope, err := e.requestJSON(ctx, credential, "/appendix/user_data", nil, false, validate)
	if err != nil {
		return nil, err
	}
	if first := dataForSeoFirstResult(envelope); first != nil {
		return first, nil
	}

	return map[string]any{}, nil
}

func (e *dataForSeoExecutor) taskResults(ctx context.Context, credential dataForSeoCredential, path string, body []any) (any, error) {
	envelope, err := e.requestJSON(ctx, credential, path, body, false, false)
	if err != nil {
		return nil, err
	}
	task := dataForSeoFirstTask(envelope)
	out := map[string]any{"results": []any{}}
	if task != nil {
		out["task"] = dataForSeoNormalizeTask(task)
		out["results"] = dataForSeoResultArray(task["result"])
	}

	return dataForSeoCompact(out), nil
}

func (e *dataForSeoExecutor) asyncTaskResults(ctx context.Context, credential dataForSeoCredential, path string, body []any, filter func(map[string]any) bool) (any, error) {
	envelope, err := e.requestJSON(ctx, credential, path, body, true, false)
	if err != nil {
		return nil, err
	}
	task := dataForSeoFirstTask(envelope)
	if task == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DataForSEO returned an asynchronous response without a task")
	}
	results := []any{}
	for _, result := range dataForSeoResultArray(task["result"]) {
		if record, ok := result.(map[string]any); ok {
			if filter == nil || filter(record) {
				results = append(results, record)
			}
		}
	}
	state := dataForSeoAsyncState(task["status_code"])
	errors := []any{}
	if state == "failed" {
		errors = append(errors, map[string]any{
			"status_code":    dataForSeoNullableNumber(task["status_code"]),
			"status_message": dataForSeoNullableString(task["status_message"]),
			"raw":            task,
		})
	}
	var cost any
	if value := dataForSeoNumberValue(envelope["cost"]); value != nil {
		cost = *value
	} else if value := dataForSeoNumberValue(task["cost"]); value != nil {
		cost = *value
	}

	return map[string]any{
		"task":    dataForSeoNormalizeAsyncTask(task, state),
		"results": results,
		"errors":  errors,
		"cost":    cost,
		"raw":     envelope,
	}, nil
}

func (e *dataForSeoExecutor) requestJSON(ctx context.Context, credential dataForSeoCredential, path string, body []any, preserveTaskStatus, validate bool) (map[string]any, error) {
	target := e.apiURL + "/" + strings.TrimPrefix(path, "/")
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target,
		Body:   body,
		Headers: map[string]string{
			"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Login+":"+credential.Password)),
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DataForSEO request failed: %s", err)
	}
	payload, parseErr := dataForSeoPayload(raw)
	if parseErr != nil {
		return nil, parseErr
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DataForSEO returned an invalid response")
	}
	if status < 200 || status >= 300 || !dataForSeoSuccessful(envelope["status_code"]) {
		return nil, dataForSeoError(status, envelope, validate)
	}
	if task := dataForSeoFirstTask(envelope); task != nil && !preserveTaskStatus && !dataForSeoSuccessful(task["status_code"]) {
		return nil, dataForSeoTaskError(task, validate)
	}

	return envelope, nil
}

func dataForSeoPayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DataForSEO returned invalid JSON")
	}

	return payload, nil
}

func dataForSeoFirstTask(envelope map[string]any) map[string]any {
	tasks, ok := envelope["tasks"].([]any)
	if !ok || len(tasks) == 0 {
		return nil
	}
	task, _ := tasks[0].(map[string]any)

	return task
}

func dataForSeoFirstResult(envelope map[string]any) map[string]any {
	task := dataForSeoFirstTask(envelope)
	if task == nil {
		return nil
	}
	results := dataForSeoResultArray(task["result"])
	if len(results) == 0 {
		return nil
	}
	record, _ := results[0].(map[string]any)

	return record
}

func dataForSeoResultArray(value any) []any {
	array, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func dataForSeoNormalizeTask(task map[string]any) map[string]any {
	return dataForSeoCompact(map[string]any{
		"id":             dataForSeoNullableString(task["id"]),
		"status_code":    dataForSeoNullableNumber(task["status_code"]),
		"status_message": dataForSeoNullableString(task["status_message"]),
		"time":           dataForSeoNullableString(task["time"]),
		"cost":           dataForSeoNullableNumber(task["cost"]),
		"result_count":   dataForSeoNullableNumber(task["result_count"]),
	})
}

func dataForSeoNormalizeAsyncTask(task map[string]any, state string) map[string]any {
	path := []any{}
	if parts, ok := task["path"].([]any); ok {
		for _, part := range parts {
			if text, ok := part.(string); ok {
				path = append(path, text)
			}
		}
	}
	data, _ := task["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	id, _ := task["id"].(string)

	return map[string]any{
		"id":             id,
		"state":          state,
		"status_code":    dataForSeoNullableNumber(task["status_code"]),
		"status_message": dataForSeoNullableString(task["status_message"]),
		"time":           dataForSeoNullableString(task["time"]),
		"cost":           dataForSeoNullableNumber(task["cost"]),
		"result_count":   dataForSeoNullableNumber(task["result_count"]),
		"path":           path,
		"data":           data,
		"raw":            task,
	}
}

func dataForSeoAsyncState(statusCode any) string {
	number := dataForSeoNumberValue(statusCode)
	if number == nil {
		return "failed"
	}
	switch *number {
	case 20000:
		return "succeeded"
	case 20100, 40601, 40602:
		return "running"
	default:
		return "failed"
	}
}

func dataForSeoSupportedAmazonReadyTask(result map[string]any) bool {
	searchEngine, _ := result["se"].(string)
	taskType, _ := result["se_type"].(string)

	return searchEngine == "amazon" && (taskType == "products" || taskType == "asin" || taskType == "sellers")
}

func dataForSeoError(httpStatus int, envelope map[string]any, validate bool) error {
	message, _ := envelope["status_message"].(string)
	if message == "" {
		message = "DataForSEO request failed"
	}
	statusCode := dataForSeoNullableNumber(envelope["status_code"])
	isAuthError := httpStatus == 401 || httpStatus == 403 || statusCode == int64(40100)
	full := "DataForSEO request failed (HTTP " + strconv.Itoa(httpStatus) + ", status_code " + dataForSeoStatusText(statusCode) + "): " + message
	if validate {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", full)
	}
	if isAuthError {
		return providers.ProviderStatusError(http.StatusUnauthorized, full)
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", full)
}

func dataForSeoTaskError(task map[string]any, validate bool) error {
	message, _ := task["status_message"].(string)
	if message == "" {
		message = "DataForSEO task failed"
	}
	statusCode := dataForSeoNullableNumber(task["status_code"])
	isAuthError := statusCode == int64(40100)
	full := "DataForSEO task failed (status_code " + dataForSeoStatusText(statusCode) + "): " + message
	if validate {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", full)
	}
	if isAuthError {
		return providers.ProviderStatusError(http.StatusUnauthorized, full)
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", full)
}

func dataForSeoStatusText(value any) string {
	if value == nil {
		return "unknown"
	}

	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(jsonNumberText(value), "\n", " "), "\r", " "))
}

func jsonNumberText(value any) string {
	if number, ok := value.(int64); ok {
		return strconv.FormatInt(number, 10)
	}
	if number, ok := value.(float64); ok {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}

	return ""
}

func dataForSeoSuccessful(statusCode any) bool {
	number := dataForSeoNumberValue(statusCode)

	return number == nil || (*number >= 20000 && *number < 30000)
}

func dataForSeoNumberValue(value any) *float64 {
	var number float64
	switch typed := value.(type) {
	case float64:
		number = typed
	case int64:
		number = float64(typed)
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return nil
		}
		number = parsed
	default:
		return nil
	}

	return &number
}

func dataForSeoNullableNumber(value any) any {
	number := dataForSeoNumberValue(value)
	if number == nil {
		return nil
	}
	if *number == float64(int64(*number)) {
		return int64(*number)
	}

	return *number
}

func dataForSeoNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func dataForSeoCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func dataForSeoRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return strings.TrimSpace(text), nil
}

func dataForSeoOptionalString(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}

	return strings.TrimSpace(text)
}

func dataForSeoRequiredStringArray(value any, field string) ([]any, error) {
	array, ok := value.([]any)
	if !ok || len(array) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain at least one keyword", field)
	}
	out := make([]any, 0, len(array))
	for index, item := range array {
		text, err := dataForSeoRequiredString(item, field+"["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		out = append(out, text)
	}

	return out, nil
}

func dataForSeoOptionalInteger(value any, field string) (any, error) {
	if value == nil {
		return nil, nil
	}
	number := dataForSeoNumberValue(value)
	if number == nil || *number != float64(int64(*number)) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer", field)
	}

	return int64(*number), nil
}

func dataForSeoOptionalStringArray(value any, field string) (any, error) {
	if value == nil {
		return nil, nil
	}
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string array", field)
	}
	out := make([]any, 0, len(array))
	for index, item := range array {
		text, err := dataForSeoRequiredString(item, field+"["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		out = append(out, text)
	}

	return out, nil
}

func dataForSeoOptionalJSONArray(value any, field string) (any, error) {
	if value == nil {
		return nil, nil
	}
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array", field)
	}

	return array, nil
}

func dataForSeoOptionalObject(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "object input is required")
	}

	return record, nil
}

type dataForSeoBodyOptions struct {
	requiredStrings      [][2]string
	requiredStringArrays [][2]string
	stringFields         [][2]string
	stringArrayFields    [][2]string
	integerFields        [][2]string
	booleanFields        [][2]string
	objectFields         [][2]string
	jsonArrayFields      [][2]string
	location             bool
	locationFields       bool
	list                 bool
}

func dataForSeoBody(input map[string]any, options dataForSeoBodyOptions) (map[string]any, error) {
	body := map[string]any{}
	for _, pair := range options.requiredStrings {
		value, err := dataForSeoRequiredString(input[pair[0]], pair[0])
		if err != nil {
			return nil, err
		}
		body[pair[1]] = value
	}
	for _, pair := range options.requiredStringArrays {
		value, err := dataForSeoRequiredStringArray(input[pair[0]], pair[0])
		if err != nil {
			return nil, err
		}
		body[pair[1]] = value
	}
	for _, pair := range options.stringFields {
		body[pair[1]] = dataForSeoOptionalString(input[pair[0]])
	}
	for _, pair := range options.stringArrayFields {
		value, err := dataForSeoOptionalStringArray(input[pair[0]], pair[0])
		if err != nil {
			return nil, err
		}
		body[pair[1]] = value
	}
	for _, pair := range options.integerFields {
		value, err := dataForSeoOptionalInteger(input[pair[0]], pair[0])
		if err != nil {
			return nil, err
		}
		body[pair[1]] = value
	}
	for _, pair := range options.booleanFields {
		if flag, ok := input[pair[0]].(bool); ok {
			body[pair[1]] = flag
		} else {
			body[pair[1]] = nil
		}
	}
	for _, pair := range options.objectFields {
		value, err := dataForSeoOptionalObject(input[pair[0]])
		if err != nil {
			return nil, err
		}
		body[pair[1]] = value
	}
	for _, pair := range options.jsonArrayFields {
		value, err := dataForSeoOptionalJSONArray(input[pair[0]], pair[0])
		if err != nil {
			return nil, err
		}
		body[pair[1]] = value
	}
	if options.location {
		values, err := dataForSeoLocationBody(input)
		if err != nil {
			return nil, err
		}
		for key, value := range values {
			body[key] = value
		}
	}
	if options.locationFields {
		values, err := dataForSeoLocationFieldBody(input)
		if err != nil {
			return nil, err
		}
		for key, value := range values {
			body[key] = value
		}
	}
	if options.list {
		values, err := dataForSeoListBody(input)
		if err != nil {
			return nil, err
		}
		for key, value := range values {
			body[key] = value
		}
	}

	return dataForSeoCompact(body), nil
}

type dataForSeoBacklinksOptions struct {
	stringFields [][2]string
	objectFields [][2]string
	aggregate    bool
	list         bool
}

func dataForSeoBacklinksBody(input map[string]any, options dataForSeoBacklinksOptions) (map[string]any, error) {
	stringFields := [][2]string{
		{"backlinksStatusType", "backlinks_status_type"},
		{"rankScale", "rank_scale"},
		{"tag", "tag"},
	}
	stringFields = append(stringFields, options.stringFields...)
	bodyOptions := dataForSeoBodyOptions{
		requiredStrings: [][2]string{{"target", "target"}},
		stringFields:    stringFields,
		booleanFields: [][2]string{
			{"includeSubdomains", "include_subdomains"},
			{"includeIndirectLinks", "include_indirect_links"},
			{"excludeInternalBacklinks", "exclude_internal_backlinks"},
		},
		objectFields: options.objectFields,
		list:         options.list,
	}
	if options.aggregate {
		bodyOptions.integerFields = [][2]string{{"internalListLimit", "internal_list_limit"}}
		bodyOptions.jsonArrayFields = [][2]string{{"backlinksFilters", "backlinks_filters"}}
	}

	return dataForSeoBody(input, bodyOptions)
}

func dataForSeoLocationBody(input map[string]any) (map[string]any, error) {
	locationCode, err := dataForSeoOptionalInteger(input["locationCode"], "locationCode")
	if err != nil {
		return nil, err
	}

	return dataForSeoCompact(map[string]any{
		"location_name": dataForSeoOptionalString(input["locationName"]),
		"location_code": locationCode,
		"language_name": dataForSeoOptionalString(input["languageName"]),
		"language_code": dataForSeoOptionalString(input["languageCode"]),
	}), nil
}

func dataForSeoLocationFieldBody(input map[string]any) (map[string]any, error) {
	locationCode, err := dataForSeoOptionalInteger(input["locationCode"], "locationCode")
	if err != nil {
		return nil, err
	}

	return dataForSeoCompact(map[string]any{
		"location_name": dataForSeoOptionalString(input["locationName"]),
		"location_code": locationCode,
	}), nil
}

func dataForSeoListBody(input map[string]any) (map[string]any, error) {
	limit, err := dataForSeoOptionalInteger(input["limit"], "limit")
	if err != nil {
		return nil, err
	}
	offset, err := dataForSeoOptionalInteger(input["offset"], "offset")
	if err != nil {
		return nil, err
	}
	filters, err := dataForSeoOptionalJSONArray(input["filters"], "filters")
	if err != nil {
		return nil, err
	}
	backlinksFilters, err := dataForSeoOptionalJSONArray(input["backlinksFilters"], "backlinksFilters")
	if err != nil {
		return nil, err
	}
	orderBy, err := dataForSeoOptionalStringArray(input["orderBy"], "orderBy")
	if err != nil {
		return nil, err
	}

	return dataForSeoCompact(map[string]any{
		"limit":             limit,
		"offset":            offset,
		"filters":           filters,
		"backlinks_filters": backlinksFilters,
		"order_by":          orderBy,
		"tag":               dataForSeoOptionalString(input["tag"]),
	}), nil
}

func dataForSeoAmazonTargetingBody(input map[string]any) (map[string]any, error) {
	priority, err := dataForSeoOptionalInteger(input["priority"], "priority")
	if err != nil {
		return nil, err
	}
	locationCode, err := dataForSeoOptionalInteger(input["locationCode"], "locationCode")
	if err != nil {
		return nil, err
	}
	depth, err := dataForSeoOptionalInteger(input["depth"], "depth")
	if err != nil {
		return nil, err
	}
	maxCrawlPages, err := dataForSeoOptionalInteger(input["maxCrawlPages"], "maxCrawlPages")
	if err != nil {
		return nil, err
	}
	priceMin, err := dataForSeoOptionalInteger(input["priceMin"], "priceMin")
	if err != nil {
		return nil, err
	}
	priceMax, err := dataForSeoOptionalInteger(input["priceMax"], "priceMax")
	if err != nil {
		return nil, err
	}

	return dataForSeoCompact(map[string]any{
		"priority":            priority,
		"location_name":       dataForSeoOptionalString(input["locationName"]),
		"location_code":       locationCode,
		"location_coordinate": dataForSeoOptionalString(input["locationCoordinate"]),
		"language_name":       dataForSeoOptionalString(input["languageName"]),
		"language_code":       dataForSeoOptionalString(input["languageCode"]),
		"se_domain":           dataForSeoOptionalString(input["seDomain"]),
		"tag":                 dataForSeoOptionalString(input["tag"]),
		"depth":               depth,
		"max_crawl_pages":     maxCrawlPages,
		"department":          dataForSeoOptionalString(input["department"]),
		"search_param":        dataForSeoOptionalString(input["searchParam"]),
		"price_min":           priceMin,
		"price_max":           priceMax,
		"sort_by":             dataForSeoOptionalString(input["sortBy"]),
	}), nil
}

func dataForSeoAmazonProductsBody(input map[string]any) (map[string]any, error) {
	keyword, err := dataForSeoRequiredString(input["keyword"], "keyword")
	if err != nil {
		return nil, err
	}
	body, err := dataForSeoAmazonTargetingBody(input)
	if err != nil {
		return nil, err
	}
	body["keyword"] = keyword
	if raw, ok := input["url"]; ok {
		if text := dataForSeoOptionalString(raw); text != nil {
			body["url"] = text
		}
	}

	return dataForSeoCompact(body), nil
}

func dataForSeoAmazonIdentifierBody(input map[string]any) (map[string]any, error) {
	asin, err := dataForSeoRequiredString(input["asin"], "asin")
	if err != nil {
		return nil, err
	}
	body, err := dataForSeoAmazonTargetingBody(input)
	if err != nil {
		return nil, err
	}
	body["asin"] = asin

	return body, nil
}

func dataForSeoGoogleOrganicBody(input map[string]any) (map[string]any, error) {
	keyword, err := dataForSeoRequiredString(input["keyword"], "keyword")
	if err != nil {
		return nil, err
	}
	locationCode, err := dataForSeoOptionalInteger(input["locationCode"], "locationCode")
	if err != nil {
		return nil, err
	}
	depth, err := dataForSeoOptionalInteger(input["depth"], "depth")
	if err != nil {
		return nil, err
	}

	return dataForSeoCompact(map[string]any{
		"keyword":       keyword,
		"location_name": dataForSeoOptionalString(input["locationName"]),
		"location_code": locationCode,
		"language_name": dataForSeoOptionalString(input["languageName"]),
		"language_code": dataForSeoOptionalString(input["languageCode"]),
		"device":        dataForSeoOptionalString(input["device"]),
		"os":            dataForSeoOptionalString(input["os"]),
		"depth":         depth,
		"tag":           dataForSeoOptionalString(input["tag"]),
	}), nil
}

func dataForSeoGoogleAdsSearchVolumeBody(input map[string]any) (map[string]any, error) {
	keywords, err := dataForSeoRequiredStringArray(input["keywords"], "keywords")
	if err != nil {
		return nil, err
	}
	locationCode, err := dataForSeoOptionalInteger(input["locationCode"], "locationCode")
	if err != nil {
		return nil, err
	}

	return dataForSeoCompact(map[string]any{
		"keywords":      keywords,
		"location_name": dataForSeoOptionalString(input["locationName"]),
		"location_code": locationCode,
		"language_name": dataForSeoOptionalString(input["languageName"]),
		"language_code": dataForSeoOptionalString(input["languageCode"]),
		"tag":           dataForSeoOptionalString(input["tag"]),
	}), nil
}

func dataForSeoKeywordSuggestionsBody(input map[string]any) (map[string]any, error) {
	keyword, err := dataForSeoRequiredString(input["keyword"], "keyword")
	if err != nil {
		return nil, err
	}
	locationCode, err := dataForSeoOptionalInteger(input["locationCode"], "locationCode")
	if err != nil {
		return nil, err
	}
	limit, err := dataForSeoOptionalInteger(input["limit"], "limit")
	if err != nil {
		return nil, err
	}
	var includeSeed any
	if flag, ok := input["includeSeedKeyword"].(bool); ok {
		includeSeed = flag
	}

	return dataForSeoCompact(map[string]any{
		"keyword":              keyword,
		"location_name":        dataForSeoOptionalString(input["locationName"]),
		"location_code":        locationCode,
		"language_name":        dataForSeoOptionalString(input["languageName"]),
		"language_code":        dataForSeoOptionalString(input["languageCode"]),
		"limit":                limit,
		"include_seed_keyword": includeSeed,
		"tag":                  dataForSeoOptionalString(input["tag"]),
	}), nil
}

// dataForSeoProxy forwards caller requests to DataForSEO with Basic auth,
// reusing the bounded generic proxy.
type dataForSeoProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewDataForSeoProxy() *dataForSeoProxy {
	return &dataForSeoProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Basic " + apiKey
		},
	}}
}

func (p *dataForSeoProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readDataForSeoCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": dataForSeoAPIBaseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.Login + ":" + credential.Password)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DataForSEO Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
