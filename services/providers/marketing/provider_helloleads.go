package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	helloleadsBaseURL               = "https://app.helloleads.io"
	helloleadsFormDefinitionPath    = "/index.php/api/event/eventAutoFormFields"
	helloleadsRecaptchaSettingsPath = "/index.php/api/event/getGeneralSettings"
	helloleadsSubmitPath            = "/index.php/app/account/visitorKeyPost"
)

type helloleadsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHelloleadsExecutor() *helloleadsExecutor {
	return &helloleadsExecutor{client: http.DefaultClient, baseURL: helloleadsBaseURL}
}

type helloleadsField struct {
	name             string
	label            string
	fieldType        string
	required         bool
	placeholder      any
	acceptsMultiple  bool
	allowsFileUpload bool
	custom           bool
	options          []any
	hiddenValue      any
}

type helloleadsForm struct {
	organizationID    any
	eventID           any
	country           any
	mobileCode        any
	requiresRecaptcha bool
	fields            []helloleadsField
}

func (e *helloleadsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "helloleads.get_web_form_definition", "helloleads.submit_web_form":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "HelloLeads", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	form, err := e.loadWebForm(ctx, auth.QueryValue)
	if err != nil {
		return nil, err
	}

	if req.ActionID == "helloleads.get_web_form_definition" {
		fields := make([]any, 0, len(form.fields))
		for _, field := range form.fields {
			if field.fieldType == "hidden" {
				continue
			}
			fieldType := field.fieldType
			fields = append(fields, map[string]any{
				"name":             field.name,
				"label":            field.label,
				"type":             fieldType,
				"required":         field.required,
				"placeholder":      field.placeholder,
				"acceptsMultiple":  field.acceptsMultiple,
				"allowsFileUpload": field.allowsFileUpload,
				"custom":           field.custom,
				"options":          field.options,
			})
		}

		return map[string]any{
			"organizationId":    form.organizationID,
			"eventId":           form.eventID,
			"country":           form.country,
			"mobileCode":        form.mobileCode,
			"requiresRecaptcha": form.requiresRecaptcha,
			"fields":            fields,
		}, nil
	}

	if form.requiresRecaptcha {
		return nil, contract.Errorf(contract.ErrInvalidInput, "HelloLeads forms with reCAPTCHA v2 enabled are not supported by this action.")
	}
	values, ok := req.Input["values"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "submit_web_form requires a values object.")
	}
	body, err := helloleadsSubmitBody(form, values, req.Input["countryCode"])
	if err != nil {
		return nil, err
	}

	payload, err := e.postForm(ctx, e.baseURL+helloleadsSubmitPath, body)
	if err != nil {
		return nil, err
	}
	status, _ := payload["status"].(string)
	message, _ := payload["message"].(string)
	if message == "" {
		message = "HelloLeads returned an unknown submission result"
	}
	if strings.ToLower(status) != "success" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	data, _ := payload["data"].(map[string]any)

	return map[string]any{
		"successful":       true,
		"status":           status,
		"message":          message,
		"submissionAction": helloleadsNullableString(data["submissionAction"]),
		"leadFullName":     helloleadsNullableString(data["leadFullName"]),
		"visitorId":        helloleadsNullableString(data["visitorId"]),
		"userId":           helloleadsNullableString(data["userId"]),
		"eventId":          helloleadsNullableString(data["eventId"]),
		"raw":              payload,
	}, nil
}

func (e *helloleadsExecutor) loadWebForm(ctx context.Context, apiKey string) (*helloleadsForm, error) {
	query := url.Values{}
	query.Set("key", apiKey)
	payload, err := e.getJSON(ctx, e.baseURL+helloleadsFormDefinitionPath+"?"+query.Encode())
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	fields := helloleadsFields(payload["fields"])
	if len(fields) == 0 {
		message, _ := payload["message"].(string)
		if message == "" {
			message = "Invalid HelloLeads Web Form Key"
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	form := &helloleadsForm{
		organizationID: helloleadsNullableString(payload["organizationId"]),
		eventID:        helloleadsNullableString(payload["eventId"]),
		country:        helloleadsNullableString(payload["country"]),
		mobileCode:     helloleadsNullableString(payload["mobileCode"]),
		fields:         fields,
	}
	if organizationID, ok := form.organizationID.(string); ok {
		settingsQuery := url.Values{}
		settingsQuery.Set("organizationId", organizationID)
		settingsQuery.Set("recaptchaSelection", "v2")
		settings, err := e.getJSON(ctx, e.baseURL+helloleadsRecaptchaSettingsPath+"?"+settingsQuery.Encode())
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		recaptchaData, _ := settings["grecaptchaData"].([]any)
		form.requiresRecaptcha = len(recaptchaData) > 0
	}

	return form, nil
}

func (e *helloleadsExecutor) getJSON(ctx context.Context, endpoint string) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: endpoint})
	if err != nil {
		return nil, err
	}

	return helloleadsPayload(raw, status, "validate")
}

func (e *helloleadsExecutor) postForm(ctx context.Context, endpoint, body string) (map[string]any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, providers.ProviderRequestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The HelloLeads request URL is invalid.")
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("user-agent", providers.ProviderUserAgent)
	request.Header.Set("content-type", "application/x-www-form-urlencoded;charset=UTF-8")

	response, err := providers.ProviderHTTPClient(ctx, client).Do(request)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "helloleads request failed: %s.", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, providers.ProviderMaxResponseBytes+1))
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Reading the HelloLeads response failed.")
	}
	if int64(len(raw)) > providers.ProviderMaxResponseBytes {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The HelloLeads response exceeded %d bytes.", providers.ProviderMaxResponseBytes)
	}

	return helloleadsPayload(raw, response.StatusCode, "execute")
}

func helloleadsPayload(raw []byte, status int, mode string) (map[string]any, error) {
	payload := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "helloleads returned malformed JSON.")
			}
			payload = map[string]any{"message": string(raw)}
		}
	}
	if status < 200 || status >= 300 {
		return nil, helloleadsHTTPError(status, payload, mode)
	}

	return payload, nil
}

func helloleadsHTTPError(status int, payload map[string]any, mode string) error {
	message := ""
	for _, key := range []string{"message", "error", "status"} {
		if value, ok := payload[key].(string); ok && value != "" {
			message = value
			break
		}
	}
	if message == "" {
		message = "helloleads request failed with " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, message)
}

func helloleadsFields(value any) []helloleadsField {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	fields := make([]helloleadsField, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := helloleadsNonEmptyString(record["field"])
		label := helloleadsNonEmptyString(record["label"])
		if name == "" || label == "" {
			continue
		}
		fieldType := helloleadsFieldType(record["type"])
		fields = append(fields, helloleadsField{
			name:             name,
			label:            label,
			fieldType:        fieldType,
			required:         helloleadsTruthy(record["mandatory"]),
			placeholder:      helloleadsNullableString(record["placeholder"]),
			acceptsMultiple:  fieldType == "multiselect",
			allowsFileUpload: fieldType == "file",
			custom:           record["cust"] == "1" || record["cust"] == float64(1),
			options:          helloleadsOptions(record["values"]),
			hiddenValue:      helloleadsNullableString(record["values"]),
		})
	}

	return fields
}

func helloleadsFieldType(value any) string {
	text, ok := value.(string)
	if !ok {
		return "unknown"
	}
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "text field", "number":
		return "text"
	case "textarea":
		return "textarea"
	case "dropdown":
		return "dropdown"
	case "multiselect":
		return "multiselect"
	case "date":
		return "date"
	case "file":
		return "file"
	case "hidden":
		return "hidden"
	default:
		return "unknown"
	}
}

func helloleadsOptions(value any) []any {
	text, ok := value.(string)
	if !ok || text == "" {
		return []any{}
	}
	options := []any{}
	for _, item := range strings.Split(text, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			options = append(options, trimmed)
		}
	}

	return options
}

func helloleadsTruthy(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed == 1
	case string:
		normalized := strings.ToLower(strings.TrimSpace(typed))
		return normalized == "true" || normalized == "1" || normalized == "yes"
	default:
		return false
	}
}

func helloleadsSubmitBody(form *helloleadsForm, values map[string]any, countryCodeValue any) (string, error) {
	fieldMap := make(map[string]helloleadsField, len(form.fields))
	for _, field := range form.fields {
		fieldMap[field.name] = field
	}
	for key, value := range values {
		if _, ok := fieldMap[key]; !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "Unknown HelloLeads form field '%s'.", key)
		}
		if value == nil {
			continue
		}
	}

	countryCode := ""
	if text, ok := countryCodeValue.(string); ok && strings.TrimSpace(text) != "" {
		countryCode = strings.TrimSpace(text)
	}
	body := url.Values{}
	customFieldValues := map[string]string{}
	for _, field := range form.fields {
		if field.fieldType == "hidden" {
			if field.hiddenValue != nil {
				body.Add(field.name, helloleadsStringValue(field.hiddenValue))
			}
			continue
		}
		rawValue, present := values[field.name]
		if field.fieldType == "file" {
			if field.required {
				return "", contract.Errorf(contract.ErrInvalidInput, "HelloLeads form field '%s' requires file upload, which is not supported by this action.", field.label)
			}
			if present && rawValue != nil {
				return "", contract.Errorf(contract.ErrInvalidInput, "HelloLeads form field '%s' accepts file uploads, which is not supported by this action.", field.label)
			}
			continue
		}
		if field.required && helloleadsMissingValue(rawValue, field.acceptsMultiple) {
			return "", contract.Errorf(contract.ErrInvalidInput, "HelloLeads form field '%s' is required.", field.label)
		}
		if rawValue == nil {
			continue
		}
		if field.acceptsMultiple {
			items, ok := rawValue.([]any)
			if !ok {
				items = []any{rawValue}
			}
			if len(items) == 0 {
				continue
			}
			for _, item := range items {
				serialized, err := helloleadsStringify(item, field.label)
				if err != nil {
					return "", err
				}
				body.Add(field.name+"[]", serialized)
			}
			continue
		}

		serialized, err := helloleadsStringify(rawValue, field.label)
		if err != nil {
			return "", err
		}
		if field.name == "mobile" && countryCode != "" && !strings.HasPrefix(serialized, countryCode) {
			serialized = countryCode + serialized
		}
		body.Add(field.name, serialized)
		if field.custom && field.fieldType != "multiselect" {
			customFieldValues[field.name] = serialized
		}
	}
	if len(customFieldValues) > 0 {
		encoded, _ := json.Marshal(customFieldValues)
		body.Add("customlist", string(encoded))
	}
	body.Add("middleName", "")
	body.Add("cityCode", "")
	body.Add("surName", "")
	if countryCode != "" {
		body.Add("countryCode", countryCode)
	}

	return body.Encode(), nil
}

func helloleadsMissingValue(value any, acceptsMultiple bool) bool {
	if value == nil {
		return true
	}
	if acceptsMultiple {
		if items, ok := value.([]any); ok {
			return len(items) == 0
		}
		return strings.TrimSpace(helloleadsStringValue(value)) == ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) == ""
	}

	return false
}

func helloleadsStringify(value any, fieldLabel string) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(typed), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "HelloLeads form field '%s' must be a string, number, boolean, or string array.", fieldLabel)
	}
}

func helloleadsStringValue(value any) string {
	serialized, _ := helloleadsStringify(value, "")

	return serialized
}

func helloleadsNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func helloleadsNonEmptyString(value any) string {
	text, _ := value.(string)

	return text
}
