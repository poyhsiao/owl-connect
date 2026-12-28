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

const datascopeAPIBaseURL = "https://www.mydatascope.com/api/external/"

type datascopeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDatascopeExecutor() *datascopeExecutor {
	return &datascopeExecutor{client: http.DefaultClient, baseURL: datascopeAPIBaseURL}
}

var datascopeActionNames = map[string]bool{
	"datascope.list_answers":                    true,
	"datascope.list_answers_with_full_metadata": true,
	"datascope.list_locations":                  true,
	"datascope.create_location":                 true,
	"datascope.update_location":                 true,
	"datascope.list_list_elements":              true,
	"datascope.get_list_element":                true,
	"datascope.create_list_element":             true,
	"datascope.update_list_element":             true,
}

func (e *datascopeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !datascopeActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DataScope", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var query url.Values
	var body any
	switch req.ActionID {
	case "datascope.list_answers", "datascope.list_answers_with_full_metadata":
		if req.ActionID == "datascope.list_answers" {
			path = "v2/answers"
		} else {
			path = "answers"
		}
		query, err = datascopeAnswersQuery(req.Input, req.ActionID == "datascope.list_answers")
		if err != nil {
			return nil, err
		}
	case "datascope.list_locations":
		path = "locations"
	case "datascope.create_location":
		method, path = http.MethodPost, "locations"
		body = map[string]any{"location": datascopeLocationPayload(req.Input)}
	case "datascope.update_location":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "locationId")
		if err != nil || !ok || id <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "locationId must be a positive integer.")
		}
		method, path = http.MethodPost, "locations/"+strconv.Itoa(id)
		body = map[string]any{"location": datascopeLocationPayload(req.Input)}
	case "datascope.list_list_elements":
		metadataType, err := providers.ProviderInputString(req.Input, "metadataType")
		if err != nil {
			return nil, err
		}
		path = "metadata_objects"
		query = url.Values{"metadata_type": {metadataType}}
	case "datascope.get_list_element":
		metadataType, err := providers.ProviderInputString(req.Input, "metadataType")
		if err != nil {
			return nil, err
		}
		id, ok, err := providers.ProviderOptionalInt(req.Input, "elementId")
		if err != nil || !ok || id <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "elementId must be a positive integer.")
		}
		path = "metadata_object"
		query = url.Values{"metadata_type": {metadataType}, "metadata_id": {strconv.Itoa(id)}}
	case "datascope.create_list_element":
		metadataType, err := providers.ProviderInputString(req.Input, "metadataType")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "metadata_object"
		query = url.Values{"metadata_type": {metadataType}}
		body = map[string]any{"list_object": datascopePick(req.Input, "code", "name", "description", "attribute1", "attribute2")}
	case "datascope.update_list_element":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "elementId")
		if err != nil || !ok || id <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "elementId must be a positive integer.")
		}
		method, path = http.MethodPost, "metadata_object/"+strconv.Itoa(id)
		body = map[string]any{"list_object": datascopePick(req.Input, "code", "name", "description", "attribute1", "attribute2")}
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := datascopeErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "datascope.list_answers", "datascope.list_answers_with_full_metadata":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "DataScope returned a malformed answers list."), secret)
		}
		answers := make([]any, 0, len(items))
		for _, item := range items {
			answers = append(answers, datascopeNormalizeAnswer(item, req.ActionID == "datascope.list_answers_with_full_metadata"))
		}
		return map[string]any{"answers": answers}, nil
	case "datascope.list_locations":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "DataScope returned a malformed locations list."), secret)
		}
		locations := make([]any, 0, len(items))
		for _, item := range items {
			locations = append(locations, datascopeNormalizeLocation(item))
		}
		return map[string]any{"locations": locations}, nil
	case "datascope.create_location", "datascope.update_location":
		return map[string]any{"location": datascopeNormalizeLocation(payload)}, nil
	case "datascope.list_list_elements":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "DataScope returned a malformed elements list."), secret)
		}
		elements := make([]any, 0, len(items))
		for _, item := range items {
			elements = append(elements, datascopeNormalizeElement(item))
		}
		return map[string]any{"elements": elements}, nil
	default:
		return map[string]any{"element": datascopeNormalizeElement(payload)}, nil
	}
}

func datascopeLocationPayload(input map[string]any) map[string]any {
	payload := datascopePick(input,
		"code", "name", "description", "address", "city", "country", "region",
		"latitude", "longitude", "phone", "email")
	for inputKey, outputKey := range map[string]string{"companyCode": "company_code", "companyName": "company_name"} {
		if value, ok := input[inputKey]; ok && value != nil {
			payload[outputKey] = value
		}
	}

	return payload
}

func datascopePick(input map[string]any, keys ...string) map[string]any {
	result := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			result[key] = value
		}
	}

	return result
}

func datascopeAnswersQuery(input map[string]any, includePagination bool) (url.Values, error) {
	query := url.Values{}
	for inputKey, queryKey := range map[string]string{"formId": "form_id", "userId": "user_id", "locationId": "location_id"} {
		value, ok, err := providers.ProviderOptionalInt(input, inputKey)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(queryKey, strconv.Itoa(value))
		}
	}
	for inputKey, queryKey := range map[string]string{"startAt": "start", "endAt": "end"} {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
	if includePagination {
		if value, ok := input["dateModified"].(bool); ok {
			query.Set("date_modified", strconv.FormatBool(value))
		}
		for inputKey, queryKey := range map[string]string{"limit": "limit", "offset": "offset"} {
			value, ok, err := providers.ProviderOptionalInt(input, inputKey)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(queryKey, strconv.Itoa(value))
			}
		}
	}

	return query, nil
}

func datascopeNormalizeAnswer(value any, fullMetadata bool) map[string]any {
	record, _ := value.(map[string]any)
	out := map[string]any{
		"formId":       record["form_id"],
		"formAnswerId": record["form_answer_id"],
	}
	if fullMetadata {
		questions, _ := record["answers"].([]any)
		normalized := make([]any, 0, len(questions))
		for _, item := range questions {
			normalized = append(normalized, datascopeNormalizeQuestion(item))
		}
		out["questions"] = normalized
	} else {
		answers := make(map[string]any)
		for key, item := range record {
			if !datascopeReservedAnswerKeys[key] {
				answers[key] = item
			}
		}
		out["answers"] = answers
	}
	for inputKey, responseKey := range map[string]string{
		"formCode": "form_code", "formName": "form_name", "formState": "form_state",
		"userName": "user_name", "userIdentifier": "user_identifier", "createdAt": "created_at",
		"updatedAt": "updated_at", "latitude": "latitude", "longitude": "longitude",
		"finished": "finished", "assignId": "assign_id", "assignInternalId": "assign_internal_id",
		"assignLocationName": "assign_location_name", "assignLocationDescription": "assign_location_description",
		"assignLocationCode": "assign_location_code",
	} {
		if v, ok := record[responseKey]; ok {
			out[inputKey] = v
		}
	}
	if _, ok := out["formCode"]; !ok {
		if code, ok := record["code"].(string); ok && code != "" {
			out["formCode"] = code
		}
	}

	return out
}

func datascopeNormalizeQuestion(value any) map[string]any {
	record, _ := value.(map[string]any)
	out := make(map[string]any, len(record))
	for camel, source := range map[string]string{
		"formId": "form_id", "formAnswerId": "form_answer_id", "formCode": "form_code",
		"formState": "form_state", "questionId": "question_id", "questionName": "question_name",
		"name": "name", "questionValue": "question_value", "questionType": "question_type",
		"subformIndex": "subform_index", "metadataType": "metadata_type", "metadataId": "metadata_id",
	} {
		if v, ok := record[source]; ok {
			out[camel] = v
		}
	}
	if _, ok := out["questionValue"]; !ok {
		if v, ok := record["questionValue"]; ok {
			out["questionValue"] = v
		}
	}

	return out
}

var datascopeReservedAnswerKeys = map[string]bool{
	"form_id": true, "form_name": true, "form_answer_id": true, "code": true, "form_code": true,
	"form_state": true, "created_at": true, "updated_at": true, "user_name": true, "user_identifier": true,
	"latitude": true, "longitude": true, "answers": true, "finished": true, "assign_id": true,
	"assign_internal_id": true, "assign_location_name": true, "assign_location_description": true,
	"assign_location_code": true,
}

func datascopeNormalizeLocation(value any) map[string]any {
	record, _ := value.(map[string]any)
	return datascopeCompact(map[string]any{
		"id": record["id"], "name": record["name"], "code": record["code"], "description": record["description"],
		"address": record["address"], "city": record["city"], "country": record["country"], "region": record["region"],
		"latitude": record["latitude"], "longitude": record["longitude"], "phone": record["phone"], "email": record["email"],
		"companyCode": record["company_code"], "companyName": record["company_name"],
	})
}

func datascopeNormalizeElement(value any) map[string]any {
	record, _ := value.(map[string]any)
	return datascopeCompact(map[string]any{
		"id": record["id"], "name": record["name"], "metadataType": record["metadata_type"],
		"code": record["code"], "description": record["description"],
		"attribute1": record["attribute1"], "attribute2": record["attribute2"],
		"listId": record["list_id"], "accountId": record["account_id"],
		"createdAt": record["created_at"], "updatedAt": record["updated_at"],
	})
}

func datascopeCompact(record map[string]any) map[string]any {
	out := make(map[string]any, len(record))
	for key, value := range record {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func datascopeErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if value, ok := item.(string); ok && value != "" {
				return value
			}
		}
	}

	return ""
}
