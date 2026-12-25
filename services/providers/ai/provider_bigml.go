package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bigmlAPIBaseURL = "https://bigml.io/andromeda"

type bigmlCredential struct {
	APIKey   string `json:"apiKey"`
	Username string `json:"username"`
}

// bigmlExecutor implements the BigML model and prediction actions.
type bigmlExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBigmlExecutor() *bigmlExecutor {
	return &bigmlExecutor{client: http.DefaultClient, baseURL: bigmlAPIBaseURL}
}

func (e *bigmlExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readBigmlCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bigml.list_models":
		query, err := bigmlListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodGet, "/model", query, nil)
		if err != nil {
			return nil, err
		}
		objects, pagination, err := bigmlList(payload, "model")
		if err != nil {
			return nil, err
		}
		models := make([]any, len(objects))
		for index, item := range objects {
			record, err := bigmlObject(item, "models["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, err
			}
			if models[index], err = bigmlModelSummary(record); err != nil {
				return nil, err
			}
		}
		return map[string]any{"models": models, "pagination": pagination}, nil
	case "bigml.get_model":
		modelID, err := providers.ProviderInputString(req.Input, "modelId")
		if err != nil {
			return nil, err
		}
		resource, err := bigmlResource(modelID, "model", "modelId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := bigmlSetIntQuery(query, "limit", req.Input["fieldLimit"]); err != nil {
			return nil, err
		}
		if err := bigmlSetIntQuery(query, "offset", req.Input["fieldOffset"]); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodGet, "/"+resource, query, nil)
		if err != nil {
			return nil, err
		}
		record, err := bigmlObject(payload, "model")
		if err != nil {
			return nil, err
		}
		model, err := bigmlModelSummary(record)
		if err != nil {
			return nil, err
		}
		model["objectiveField"] = bigmlNullableString(record["objective_field"])
		model["objectiveFieldName"] = bigmlNullableString(record["objective_field_name"])
		model["inputFields"] = bigmlStringArray(record["input_fields"])
		model["fields"] = bigmlObjectOrEmpty(record["fields"])
		fieldPagination, err := bigmlFieldPagination(record["fields_meta"])
		if err != nil {
			return nil, err
		}
		model["fieldPagination"] = fieldPagination
		return map[string]any{"model": model}, nil
	case "bigml.create_prediction":
		modelID, err := providers.ProviderInputString(req.Input, "modelId")
		if err != nil {
			return nil, err
		}
		model, err := bigmlResource(modelID, "model", "modelId")
		if err != nil {
			return nil, err
		}
		inputData, ok := req.Input["inputData"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "inputData must be an object")
		}
		body := map[string]any{"model": model, "input_data": inputData}
		if name := bigmlTrimmed(req.Input["name"]); name != "" {
			body["name"] = name
		}
		if description := bigmlTrimmed(req.Input["description"]); description != "" {
			body["description"] = description
		}
		if project, ok := req.Input["project"]; ok && project != nil {
			value, err := bigmlResource(project, "project", "project")
			if err != nil {
				return nil, err
			}
			body["project"] = value
		}
		tags, err := bigmlTags(req.Input["tags"])
		if err != nil {
			return nil, err
		}
		if tags != nil {
			body["tags"] = tags
		}
		if missingStrategy, ok, err := providers.ProviderOptionalInt(req.Input, "missingStrategy"); err != nil {
			return nil, err
		} else if ok {
			body["missing_strategy"] = missingStrategy
		}
		if explain, ok := req.Input["explain"].(bool); ok {
			body["explain"] = explain
		}
		if operatingKind := bigmlTrimmed(req.Input["operatingKind"]); operatingKind != "" {
			body["operating_kind"] = operatingKind
		}
		payload, err := e.request(ctx, credential, http.MethodPost, "/prediction", nil, body)
		if err != nil {
			return nil, err
		}
		record, err := bigmlObject(payload, "prediction")
		if err != nil {
			return nil, err
		}
		prediction, err := bigmlPrediction(record)
		if err != nil {
			return nil, err
		}
		return map[string]any{"prediction": prediction}, nil
	case "bigml.get_prediction":
		predictionID, err := providers.ProviderInputString(req.Input, "predictionId")
		if err != nil {
			return nil, err
		}
		resource, err := bigmlResource(predictionID, "prediction", "predictionId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodGet, "/"+resource, nil, nil)
		if err != nil {
			return nil, err
		}
		record, err := bigmlObject(payload, "prediction")
		if err != nil {
			return nil, err
		}
		prediction, err := bigmlPrediction(record)
		if err != nil {
			return nil, err
		}
		return map[string]any{"prediction": prediction}, nil
	case "bigml.list_predictions":
		query, err := bigmlListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodGet, "/prediction", query, nil)
		if err != nil {
			return nil, err
		}
		objects, pagination, err := bigmlList(payload, "prediction")
		if err != nil {
			return nil, err
		}
		predictions := make([]any, len(objects))
		for index, item := range objects {
			record, err := bigmlObject(item, "predictions["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, err
			}
			predictions[index], err = bigmlPrediction(record)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"predictions": predictions, "pagination": pagination}, nil
	case "bigml.delete_prediction":
		predictionID, err := providers.ProviderInputString(req.Input, "predictionId")
		if err != nil {
			return nil, err
		}
		resource, err := bigmlResource(predictionID, "prediction", "predictionId")
		if err != nil {
			return nil, err
		}
		if _, err := e.request(ctx, credential, http.MethodDelete, "/"+resource, nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "resource": resource}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func readBigmlCredential(credentials string) (bigmlCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return bigmlCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The BigML Connection has no api_key credential.")
	}
	var credential bigmlCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return bigmlCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The BigML Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.Username = strings.TrimSpace(credential.Username)
	if credential.APIKey == "" {
		return bigmlCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The BigML Connection credential needs an apiKey.")
	}
	if credential.Username == "" {
		return bigmlCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "username is required")
	}

	return credential, nil
}

func (e *bigmlExecutor) request(ctx context.Context, credential bigmlCredential, method, path string, query url.Values, body any) (any, error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("username", credential.Username)
	query.Set("api_key", credential.APIKey)
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimPrefix(path, "/") + "?" + query.Encode()

	call := providers.ProviderCall{Method: method, URL: target, Headers: map[string]string{"accept": "application/json"}}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BigML returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(bigmlErrorMessage(payload, status), credential.APIKey))
	}

	return payload, nil
}

func bigmlErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if message := bigmlPayloadString(record["message"]); message != "" {
			return message
		}
		if errorRecord, ok := record["error"].(map[string]any); ok {
			if message := bigmlPayloadString(errorRecord["message"]); message != "" {
				return message
			}
		}
		if statusRecord, ok := record["status"].(map[string]any); ok {
			if message := bigmlPayloadString(statusRecord["message"]); message != "" {
				return message
			}
		}
	}

	return "BigML request failed with HTTP " + strconv.Itoa(status)
}

func bigmlPayloadString(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

func bigmlListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	limit, hasLimit, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return nil, err
	}
	if hasLimit {
		query.Set("limit", strconv.Itoa(limit))
	}
	offset, hasOffset, err := providers.ProviderOptionalInt(input, "offset")
	if err != nil {
		return nil, err
	}
	if hasOffset {
		query.Set("offset", strconv.Itoa(offset))
	}
	if orderBy := bigmlTrimmed(input["orderBy"]); orderBy != "" {
		query.Set("order_by", orderBy)
	}
	if project := bigmlTrimmed(input["project"]); project != "" {
		resource, err := bigmlResource(project, "project", "project")
		if err != nil {
			return nil, err
		}
		query.Set("project", resource)
	}
	if nameContains := bigmlTrimmed(input["nameContains"]); nameContains != "" {
		query.Set("name__icontains", nameContains)
	}

	return query, nil
}

func bigmlSetIntQuery(query url.Values, name string, value any) error {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{name: value}, name)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(number))
	}

	return nil
}

func bigmlList(payload any, name string) ([]any, map[string]any, error) {
	record, err := bigmlObject(payload, name+" list")
	if err != nil {
		return nil, nil, err
	}
	objects, ok := record["objects"].([]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "BigML %s list response did not include objects", name)
	}
	meta, err := bigmlObject(record["meta"], name+" list meta")
	if err != nil {
		return nil, nil, err
	}
	totalCount, err := bigmlNonNegative(meta["total_count"], "meta.total_count")
	if err != nil {
		return nil, nil, err
	}
	limit, err := bigmlPositive(meta["limit"], "meta.limit")
	if err != nil {
		return nil, nil, err
	}
	offset, err := bigmlNonNegative(meta["offset"], "meta.offset")
	if err != nil {
		return nil, nil, err
	}
	var nextOffset, previousOffset any
	if bigmlTrimmed(meta["next"]) != "" {
		nextOffset = offset + limit
	}
	if bigmlTrimmed(meta["previous"]) != "" {
		previousOffset = max(0, offset-limit)
	}

	return objects, map[string]any{
		"totalCount":     totalCount,
		"limit":          limit,
		"offset":         offset,
		"nextOffset":     nextOffset,
		"previousOffset": previousOffset,
	}, nil
}

func bigmlModelSummary(record map[string]any) (map[string]any, error) {
	status, err := bigmlStatus(record["status"])
	if err != nil {
		return nil, err
	}
	code, _ := status["code"].(int)
	resource, err := bigmlResourceString(record["resource"], "model", "model.resource")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"resource": resource,
		"name":     bigmlNullableString(record["name"]),
		"created":  bigmlNullableString(record["created"]),
		"updated":  bigmlNullableString(record["updated"]),
		"project":  bigmlNullableString(record["project"]),
		"state":    bigmlState(code),
		"status":   status,
	}, nil
}

func bigmlPrediction(record map[string]any) (map[string]any, error) {
	status, err := bigmlStatus(record["status"])
	if err != nil {
		return nil, err
	}
	code, _ := status["code"].(int)
	output := record["output"]
	if output != nil {
		switch output.(type) {
		case string, float64:
		default:
			return nil, contract.Errorf(contract.ErrProviderRequest, "BigML prediction output was not scalar")
		}
	}
	inputData, _ := record["input_data"].(map[string]any)
	if inputData == nil {
		inputData = map[string]any{}
	}
	prediction, _ := record["prediction"].(map[string]any)
	if prediction == nil {
		prediction = map[string]any{}
	}
	resource, err := bigmlResourceString(record["resource"], "prediction", "prediction.resource")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"resource":           resource,
		"name":               bigmlNullableString(record["name"]),
		"created":            bigmlNullableString(record["created"]),
		"updated":            bigmlNullableString(record["updated"]),
		"model":              bigmlNullableString(record["model"]),
		"project":            bigmlNullableString(record["project"]),
		"inputData":          inputData,
		"output":             output,
		"prediction":         prediction,
		"confidence":         bigmlNullableNumber(record["confidence"]),
		"objectiveFieldName": bigmlNullableString(record["objective_field_name"]),
		"state":              bigmlState(code),
		"status":             status,
	}, nil
}

func bigmlStatus(value any) (map[string]any, error) {
	status, err := bigmlObject(value, "status")
	if err != nil {
		return nil, err
	}
	code, ok := bigmlInteger(status["code"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BigML status did not include an integer code")
	}
	return map[string]any{
		"code":     code,
		"message":  bigmlNullableString(status["message"]),
		"progress": bigmlNullableNumber(status["progress"]),
	}, nil
}

func bigmlState(code int) string {
	switch code {
	case 0:
		return "waiting"
	case 1:
		return "queued"
	case 2:
		return "started"
	case 3:
		return "in_progress"
	case 4:
		return "summarized"
	case 5:
		return "finished"
	case -1:
		return "faulty"
	default:
		return "unknown"
	}
}

func bigmlFieldPagination(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	meta, err := bigmlObject(value, "fields_meta")
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}
	for _, name := range []string{"count", "limit", "offset", "total"} {
		number, err := bigmlNullableNonNegative(meta[name], "fields_meta."+name)
		if err != nil {
			return nil, err
		}
		fields[name] = number
	}

	return fields, nil
}

func bigmlResource(value any, kind, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	resource := strings.TrimSpace(text)
	parts := strings.Split(resource, "/")
	switch {
	case len(parts) == 1:
		id, err := bigmlSafeID(parts[0], field)
		if err != nil {
			return "", err
		}

		return kind + "/" + id, nil
	case len(parts) == 2 && parts[0] == kind:
		id, err := bigmlSafeID(parts[1], field)
		if err != nil {
			return "", err
		}

		return kind + "/" + id, nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be %s/ID or a bare ID", field, kind)
	}
}

func bigmlSafeID(value, field string) (string, error) {
	if value == "" || value == "." || value == ".." || providers.JSEncode(value) != value {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s contains invalid URL path characters", field)
	}

	return value, nil
}

func bigmlResourceString(value any, kind, field string) (string, error) {
	text := bigmlTrimmed(value)
	if !strings.HasPrefix(text, kind+"/") {
		return "", contract.Errorf(contract.ErrProviderRequest, "BigML %s was invalid", field)
	}

	return text, nil
}

func bigmlObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BigML %s must be an object", field)
	}

	return record, nil
}

func bigmlObjectOrEmpty(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

func bigmlNonNegative(value any, field string) (int, error) {
	number, ok := bigmlInteger(value)
	if !ok || number < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "BigML %s must be non-negative", field)
	}

	return number, nil
}

func bigmlPositive(value any, field string) (int, error) {
	number, err := bigmlNonNegative(value, field)
	if err != nil {
		return 0, err
	}
	if number == 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "BigML %s must be positive", field)
	}

	return number, nil
}

func bigmlNullableNonNegative(value any, field string) (any, error) {
	if value == nil {
		return nil, nil
	}

	return bigmlNonNegative(value, field)
}

func bigmlInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	}

	return 0, false
}

func bigmlTrimmed(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

func bigmlNullableString(value any) any {
	text := strings.TrimSpace(bigmlString(value))
	if text == "" {
		return nil
	}

	return text
}

func bigmlString(value any) string {
	text, _ := value.(string)

	return text
}

func bigmlNullableNumber(value any) any {
	number, ok := value.(float64)
	if !ok {
		return nil
	}

	return number
}

func bigmlStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	stringsOut := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			stringsOut = append(stringsOut, text)
		}
	}

	return stringsOut
}

func bigmlTags(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array")
	}
	tags := make([]string, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "tag must be a non-empty string.")
		}
		tags[index] = strings.TrimSpace(text)
	}

	return tags, nil
}

// bigmlProxy forwards caller requests to BigML with the stored API key and
// username as query parameters.
type bigmlProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBigmlProxy() *bigmlProxy {
	return &bigmlProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: bigmlAPIBaseURL,
	}
}

func (p *bigmlProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readBigmlCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	query := make(map[string][]string, len(req.Query)+2)
	for name, values := range req.Query {
		query[name] = values
	}
	query["api_key"] = []string{credential.APIKey}
	query["username"] = []string{credential.Username}
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BigML Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		err = providers.ProviderRedactError(err, credential.APIKey)
		return nil, providers.ProviderRedactError(err, credential.Username)
	}
	if response != nil {
		body := providers.ProviderRedactKey(string(response.Body), credential.APIKey)
		body = providers.ProviderRedactKey(body, credential.Username)
		response.Body = []byte(body)
	}

	return response, nil
}
