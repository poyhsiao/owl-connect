package productivity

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

const acuityBaseURL = "https://acuityscheduling.com/api/v1"

// acuityExecutor implements the Acuity Scheduling account, calendar, availability
// and appointment actions.
type acuityExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAcuitySchedulingExecutor() *acuityExecutor {
	return &acuityExecutor{client: http.DefaultClient, baseURL: acuityBaseURL}
}

func (e *acuityExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Acuity Scheduling", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	userID := acuityCredentialField(req.Credentials, "userId")
	if _, err := strconv.Atoi(userID); err != nil || userID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "userId must be a positive numeric Acuity User ID.")
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(userID+":"+secret))

	call := func(method, path string, query url.Values, body map[string]any) (any, error) {
		return e.request(ctx, method, path, query, body, authorization, secret)
	}

	switch req.ActionID {
	case "acuity_scheduling.get_account":
		payload, err := call(http.MethodGet, "/me", nil, nil)
		if err != nil {
			return nil, err
		}
		account, err := acuityAccount(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"account": account}, nil
	case "acuity_scheduling.list_calendars":
		payload, err := call(http.MethodGet, "/calendars", nil, nil)
		if err != nil {
			return nil, err
		}
		items, err := acuityArray(payload, "calendar list")
		if err != nil {
			return nil, err
		}
		calendars := make([]any, 0, len(items))
		for _, item := range items {
			calendar, err := acuityCalendar(item)
			if err != nil {
				return nil, err
			}
			calendars = append(calendars, calendar)
		}
		return map[string]any{"calendars": calendars}, nil
	case "acuity_scheduling.list_appointment_types":
		query := url.Values{}
		if value, ok := req.Input["includeDeleted"].(bool); ok {
			query.Set("includeDeleted", strconv.FormatBool(value))
		}
		payload, err := call(http.MethodGet, "/appointment-types", query, nil)
		if err != nil {
			return nil, err
		}
		items, err := acuityArray(payload, "appointment type list")
		if err != nil {
			return nil, err
		}
		types := make([]any, 0, len(items))
		for _, item := range items {
			appointmentType, err := acuityAppointmentType(item)
			if err != nil {
				return nil, err
			}
			types = append(types, appointmentType)
		}
		return map[string]any{"appointmentTypes": types}, nil
	case "acuity_scheduling.list_intake_forms":
		payload, err := call(http.MethodGet, "/forms", nil, nil)
		if err != nil {
			return nil, err
		}
		items, err := acuityArray(payload, "intake form list")
		if err != nil {
			return nil, err
		}
		forms := make([]any, 0, len(items))
		for _, item := range items {
			form, err := acuityIntakeForm(item)
			if err != nil {
				return nil, err
			}
			forms = append(forms, form)
		}
		return map[string]any{"forms": forms}, nil
	case "acuity_scheduling.list_available_dates", "acuity_scheduling.list_available_times":
		path, field := "/availability/dates", "date"
		if req.ActionID == "acuity_scheduling.list_available_times" {
			path, field = "/availability/times", "time"
		}
		query := url.Values{}
		acuityQueryValue(query, "month", req.Input["month"])
		acuityQueryValue(query, "date", req.Input["date"])
		acuityQueryValue(query, "appointmentTypeID", req.Input["appointmentTypeId"])
		acuityQueryValue(query, "calendarID", req.Input["calendarId"])
		acuityQueryValue(query, "addonIDs[]", req.Input["addonIds"])
		acuityQueryValue(query, "timezone", req.Input["timezone"])
		acuityQueryValue(query, "ignoreAppointmentIDs[]", req.Input["ignoreAppointmentIds"])
		payload, err := call(http.MethodGet, path, query, nil)
		if err != nil {
			return nil, err
		}
		items, err := acuityArray(payload, "available "+field+" list")
		if err != nil {
			return nil, err
		}
		values := make([]any, 0, len(items))
		for _, item := range items {
			record, _ := item.(map[string]any)
			value, err := acuityResponseString(record[field], field)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return map[string]any{map[string]string{"date": "dates", "time": "times"}[field]: values}, nil
	case "acuity_scheduling.list_appointments":
		query := url.Values{}
		for queryName, inputName := range map[string]string{
			"max": "max", "minDate": "minDate", "maxDate": "maxDate", "calendarID": "calendarId",
			"appointmentTypeID": "appointmentTypeId", "canceled": "canceled", "showall": "showAll",
			"firstName": "firstName", "lastName": "lastName", "email": "email", "phone": "phone",
			"excludeForms": "excludeForms", "direction": "direction",
		} {
			acuityQueryValue(query, queryName, req.Input[inputName])
		}
		payload, err := call(http.MethodGet, "/appointments", query, nil)
		if err != nil {
			return nil, err
		}
		items, err := acuityArray(payload, "appointment list")
		if err != nil {
			return nil, err
		}
		appointments := make([]any, 0, len(items))
		for _, item := range items {
			appointment, err := acuityAppointment(item, nil)
			if err != nil {
				return nil, err
			}
			appointments = append(appointments, appointment)
		}
		return map[string]any{"appointments": appointments}, nil
	case "acuity_scheduling.get_appointment":
		appointmentID, err := acuityInputInteger(req.Input, "appointmentId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		acuityQueryValue(query, "pastFormAnswers", req.Input["pastFormAnswers"])
		payload, err := call(http.MethodGet, "/appointments/"+strconv.Itoa(appointmentID), query, nil)
		if err != nil {
			return nil, err
		}
		appointment, err := acuityAppointment(payload, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"appointment": appointment}, nil
	case "acuity_scheduling.create_appointment":
		body := map[string]any{}
		if value, ok := req.Input["datetime"].(string); ok {
			body["datetime"] = value
		}
		if value, ok := acuityInt(req.Input["appointmentTypeId"]); ok {
			body["appointmentTypeID"] = value
		}
		if value, ok := acuityInt(req.Input["calendarId"]); ok {
			body["calendarID"] = value
		}
		if value, ok := req.Input["timezone"].(string); ok {
			body["timezone"] = value
		}
		if addons := acuityNumberArray(req.Input["addonIds"]); addons != nil {
			body["addonIDs"] = addons
		}
		for key, value := range acuityWriteBody(req.Input) {
			body[key] = value
		}
		payload, err := call(http.MethodPost, "/appointments", acuityControlQuery(req.Input), body)
		if err != nil {
			return nil, err
		}
		appointment, err := acuityAppointment(payload, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"appointment": appointment}, nil
	case "acuity_scheduling.update_appointment":
		appointmentID, err := acuityInputInteger(req.Input, "appointmentId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		acuityQueryValue(query, "admin", req.Input["admin"])
		payload, err := call(http.MethodPut, "/appointments/"+strconv.Itoa(appointmentID), query, acuityWriteBody(req.Input))
		if err != nil {
			return nil, err
		}
		appointment, err := acuityAppointment(payload, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"appointment": appointment}, nil
	case "acuity_scheduling.reschedule_appointment":
		appointmentID, err := acuityInputInteger(req.Input, "appointmentId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if value, ok := req.Input["datetime"].(string); ok {
			body["datetime"] = value
		}
		if value, ok := req.Input["calendarId"]; ok {
			if value == nil {
				body["calendarID"] = nil
			} else if number, ok := acuityInt(value); ok {
				body["calendarID"] = number
			}
		}
		if value, ok := req.Input["timezone"].(string); ok {
			body["timezone"] = value
		}
		payload, err := call(http.MethodPut, "/appointments/"+strconv.Itoa(appointmentID)+"/reschedule", acuityControlQuery(req.Input), body)
		if err != nil {
			return nil, err
		}
		appointment, err := acuityAppointment(payload, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"appointment": appointment}, nil
	case "acuity_scheduling.cancel_appointment":
		appointmentID, err := acuityInputInteger(req.Input, "appointmentId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if value, ok := req.Input["cancelNote"].(string); ok {
			body["cancelNote"] = value
		}
		if value, ok := req.Input["noShow"].(bool); ok {
			body["noShow"] = value
		}
		payload, err := call(http.MethodPut, "/appointments/"+strconv.Itoa(appointmentID)+"/cancel", acuityControlQuery(req.Input), body)
		if err != nil {
			return nil, err
		}
		appointment, err := acuityAppointment(payload, &acuityCancelOverride{canceled: true})
		if err != nil {
			return nil, err
		}
		return map[string]any{"appointment": appointment}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *acuityExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, authorization, secret string) (any, error) {
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Body:    body,
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Acuity Scheduling returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, acuityErrorMessage(payload))
	}
	if payload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Acuity Scheduling returned an empty response.")
	}

	return payload, nil
}

func acuityCredentialField(credentials, field string) string {
	var credential map[string]any
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ""
	}
	value, _ := credential[field].(string)

	return strings.TrimSpace(value)
}

func acuityQueryValue(query url.Values, name string, value any) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if number, ok := acuityInt(item); ok {
				query.Add(name, strconv.Itoa(number))
			}
		}
	case bool:
		query.Set(name, strconv.FormatBool(typed))
	case int:
		query.Set(name, strconv.Itoa(typed))
	case float64:
		query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
	case string:
		if typed != "" {
			query.Set(name, typed)
		}
	}
}

func acuityControlQuery(input map[string]any) url.Values {
	query := url.Values{}
	acuityQueryValue(query, "admin", input["admin"])
	acuityQueryValue(query, "noEmail", input["noEmail"])

	return query
}

func acuityWriteBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, field := range []string{"firstName", "lastName", "email", "phone", "certificate", "notes"} {
		if value, ok := input[field].(string); ok && strings.TrimSpace(value) != "" {
			body[field] = value
		}
	}
	if fields := acuityObjectArray(input["fields"]); fields != nil {
		body["fields"] = fields
	}
	if labels := acuityUnknownArray(input["labels"]); labels != nil {
		body["labels"] = labels
	}
	if value, ok := input["smsOptIn"].(bool); ok {
		body["smsOptIn"] = value
	}

	return body
}

func acuityInputInteger(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}

	return value, nil
}

func acuityInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	}

	return 0, false
}

func acuityNumberArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	numbers := make([]any, 0, len(items))
	for _, item := range items {
		if number, ok := acuityInt(item); ok {
			numbers = append(numbers, number)
		}
	}

	return numbers
}

func acuityErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func acuityAccount(value any) (map[string]any, error) {
	record, err := acuityRecord(value, "account")
	if err != nil {
		return nil, err
	}
	id, err := acuityResponseInteger(record["id"], "id")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":             id,
		"name":           acuityNullableString(record["name"]),
		"email":          acuityNullableString(record["email"]),
		"timezone":       acuityNullableString(record["timezone"]),
		"currency":       acuityNullableString(record["currency"]),
		"schedulingPage": acuityNullableString(record["schedulingPage"]),
		"plan":           acuityNullableString(record["plan"]),
		"raw":            record,
	}, nil
}

func acuityCalendar(value any) (map[string]any, error) {
	record, err := acuityRecord(value, "calendar")
	if err != nil {
		return nil, err
	}
	id, err := acuityResponseInteger(record["id"], "id")
	if err != nil {
		return nil, err
	}
	name, err := acuityResponseString(record["name"], "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":          id,
		"name":        name,
		"email":       acuityNullableString(record["email"]),
		"timezone":    acuityNullableString(record["timezone"]),
		"description": acuityNullableString(record["description"]),
		"raw":         record,
	}, nil
}

func acuityAppointmentType(value any) (map[string]any, error) {
	record, err := acuityRecord(value, "appointment type")
	if err != nil {
		return nil, err
	}
	id, err := acuityResponseInteger(record["id"], "id")
	if err != nil {
		return nil, err
	}
	name, err := acuityResponseString(record["name"], "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":       id,
		"name":     name,
		"duration": acuityNullableInteger(record["duration"]),
		"price":    acuityNullableScalarString(record["price"]),
		"category": acuityNullableString(record["category"]),
		"active":   acuityNullableBoolean(record["active"]),
		"raw":      record,
	}, nil
}

func acuityIntakeForm(value any) (map[string]any, error) {
	record, err := acuityRecord(value, "intake form")
	if err != nil {
		return nil, err
	}
	id, err := acuityResponseInteger(record["id"], "id")
	if err != nil {
		return nil, err
	}
	name, err := acuityResponseString(record["name"], "name")
	if err != nil {
		return nil, err
	}
	fields := acuityObjectArray(record["fields"])
	if fields == nil {
		fields = []any{}
	}

	return map[string]any{
		"id":          id,
		"name":        name,
		"description": acuityNullableString(record["description"]),
		"fields":      fields,
		"raw":         record,
	}, nil
}

// acuityCancelOverride forces the canceled flag on cancel responses.
type acuityCancelOverride struct{ canceled bool }

func acuityAppointment(value any, override *acuityCancelOverride) (map[string]any, error) {
	record, err := acuityRecord(value, "appointment")
	if err != nil {
		return nil, err
	}
	id, err := acuityResponseInteger(record["id"], "id")
	if err != nil {
		return nil, err
	}
	canceled := false
	if override != nil {
		canceled = override.canceled
	} else if value, ok := record["canceled"].(bool); ok {
		canceled = value
	} else {
		_, canceled = record["noShow"]
	}
	noShow, _ := record["noShow"].(bool)
	labels := acuityUnknownArray(record["labels"])
	if labels == nil {
		labels = []any{}
	}
	forms := acuityObjectArray(record["forms"])
	if forms == nil {
		forms = []any{}
	}

	return map[string]any{
		"id":                id,
		"firstName":         acuityNullableString(record["firstName"]),
		"lastName":          acuityNullableString(record["lastName"]),
		"email":             acuityNullableString(record["email"]),
		"phone":             acuityNullableString(record["phone"]),
		"datetime":          acuityNullableString(record["datetime"]),
		"date":              acuityNullableString(record["date"]),
		"time":              acuityNullableString(record["time"]),
		"endTime":           acuityNullableString(record["endTime"]),
		"timezone":          acuityNullableString(record["timezone"]),
		"type":              acuityNullableString(record["type"]),
		"appointmentTypeId": acuityNullableInteger(record["appointmentTypeID"]),
		"calendar":          acuityNullableString(record["calendar"]),
		"calendarId":        acuityNullableInteger(record["calendarID"]),
		"duration":          acuityNullableInteger(record["duration"]),
		"canceled":          canceled,
		"noShow":            noShow,
		"notes":             acuityNullableString(record["notes"]),
		"labels":            labels,
		"forms":             forms,
		"raw":               record,
	}, nil
}

func acuityRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Acuity Scheduling %s response must be an object.", label)
	}

	return record, nil
}

func acuityArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Acuity Scheduling %s response must be an array.", label)
	}

	return items, nil
}

func acuityResponseInteger(value any, field string) (int, error) {
	if number, ok := acuityInt(value); ok {
		return number, nil
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Acuity Scheduling response field %s must be an integer.", field)
}

func acuityResponseString(value any, field string) (string, error) {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Acuity Scheduling response field %s must be a string.", field)
	}

	return text, nil
}

func acuityNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func acuityNullableScalarString(value any) any {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	}

	return nil
}

func acuityNullableInteger(value any) any {
	if number, ok := acuityInt(value); ok {
		return number
	}

	return nil
}

func acuityNullableBoolean(value any) any {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		if typed == "true" {
			return true
		}
		if typed == "false" {
			return false
		}
	}

	return nil
}

func acuityObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			objects = append(objects, object)
		}
	}

	return objects
}

func acuityUnknownArray(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}

	return nil
}
