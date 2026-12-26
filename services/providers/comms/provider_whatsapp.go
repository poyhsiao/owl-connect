package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	whatsappDefaultBaseURL = "https://graph.facebook.com/v23.0"
	whatsappWindowSeconds  = 30 * 24 * 60 * 60
)

type whatsappExecutor struct {
	client      *http.Client
	baseURL     string
	readTransit providers.TransitReader
}

func NewWhatsappExecutor(readTransit providers.TransitReader) *whatsappExecutor {
	return &whatsappExecutor{client: http.DefaultClient, baseURL: whatsappDefaultBaseURL, readTransit: readTransit}
}

type whatsappCredential struct {
	APIKey string `json:"apiKey"`
	WabaID string `json:"wabaId"`
}

func (e *whatsappExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential whatsappCredential
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "WhatsApp", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The WhatsApp Connection credential must be JSON with an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	switch req.ActionID {
	case "whatsapp.upload_media":
		return e.uploadMedia(ctx, input, auth, secret, req)
	case "whatsapp.get_template_analytics", "whatsapp.get_message_analytics", "whatsapp.get_pricing_analytics":
		return e.analytics(ctx, req.ActionID, input, &credential, auth, secret)
	default:
		method, path, query, body, err := whatsappRequestSpec(req.ActionID, input, &credential)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		payload, err := e.call(ctx, method, path, query, body, auth, secret)
		if err != nil {
			return nil, err
		}
		return whatsappTransform(req.ActionID, payload)
	}
}

func (e *whatsappExecutor) call(
	ctx context.Context, method, path string, query url.Values, body any, auth providers.APIKeyAuth, secret string,
) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := whatsappErrorMessage(value)
		if message == "" {
			message = "WhatsApp request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsApp returned invalid JSON.")
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsApp response was not an object.")
	}
	if graphError := whatsappRecord(record["error"]); graphError != nil {
		message := providers.ProviderRedactKey(whatsappErrorMessage(record), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(whatsappGraphStatus(status, graphError), message), secret)
	}
	return record, nil
}

func whatsappGraphStatus(status int, graphError map[string]any) int {
	if code, ok := providers.ProviderInteger(graphError["code"]); ok && (code == 190 || status == 401) {
		return http.StatusBadGateway
	}
	return status
}

func whatsappErrorMessage(value any) string {
	record := whatsappRecord(value)
	if record == nil {
		return ""
	}
	errorRecord := whatsappRecord(record["error"])
	if errorRecord != nil {
		for _, key := range []string{"message", "error_user_msg"} {
			if text, ok := errorRecord[key].(string); ok && text != "" {
				return text
			}
		}
	}
	return providers.ProviderRESTPayloadMessage(value)
}

func whatsappRequestSpec(action string, input map[string]any, credential *whatsappCredential) (string, string, url.Values, any, error) {
	query := url.Values{}
	switch action {
	case "whatsapp.get_phone_numbers":
		wabaID, err := whatsappWabaID(input, credential, action)
		if err != nil {
			return "", "", nil, nil, err
		}
		whatsappSetQuery(query, input, "after", "limit")
		return http.MethodGet, "/" + providers.JSEncode(wabaID) + "/phone_numbers", query, nil, nil
	case "whatsapp.get_phone_number":
		phoneID := providers.ProviderOptionalString(input, "phone_number_id")
		if phoneID == "" {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "phone_number_id is required.")
		}
		whatsappSetQuery(query, input, "fields")
		return http.MethodGet, "/" + providers.JSEncode(phoneID), query, nil, nil
	case "whatsapp.get_business_profile":
		phoneID := providers.ProviderOptionalString(input, "phone_number_id")
		if phoneID == "" {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "phone_number_id is required.")
		}
		whatsappSetQuery(query, input, "fields")
		return http.MethodGet, "/" + providers.JSEncode(phoneID) + "/whatsapp_business_profile", query, nil, nil
	case "whatsapp.get_message_templates":
		wabaID, err := whatsappWabaID(input, credential, action)
		if err != nil {
			return "", "", nil, nil, err
		}
		whatsappSetQuery(query, input, "after", "limit", "status", "category", "language", "name_or_content")
		return http.MethodGet, "/" + providers.JSEncode(wabaID) + "/message_templates", query, nil, nil
	case "whatsapp.get_template_status":
		templateID := providers.ProviderOptionalString(input, "template_id")
		if templateID == "" {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "template_id is required.")
		}
		whatsappSetQuery(query, input, "fields")
		return http.MethodGet, "/" + providers.JSEncode(templateID), query, nil, nil
	case "whatsapp.create_message_template":
		wabaID, err := whatsappWabaID(input, credential, action)
		if err != nil {
			return "", "", nil, nil, err
		}
		for _, key := range []string{"name", "category", "language"} {
			if providers.ProviderOptionalString(input, key) == "" {
				return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		}
		components, ok := input["components"].([]any)
		if !ok {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "components is required.")
		}
		body := map[string]any{
			"name":       input["name"],
			"category":   input["category"],
			"language":   input["language"],
			"components": components,
		}
		return http.MethodPost, "/" + providers.JSEncode(wabaID) + "/message_templates", query, body, nil
	case "whatsapp.delete_message_template":
		wabaID, err := whatsappWabaID(input, credential, action)
		if err != nil {
			return "", "", nil, nil, err
		}
		name := providers.ProviderOptionalString(input, "name")
		if name == "" {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
		query.Set("name", name)
		return http.MethodDelete, "/" + providers.JSEncode(wabaID) + "/message_templates", query, nil, nil
	case "whatsapp.get_media_info":
		mediaID := providers.ProviderOptionalString(input, "media_id")
		if mediaID == "" {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "media_id is required.")
		}
		return http.MethodGet, "/" + providers.JSEncode(mediaID), query, nil, nil
	default:
		if !whatsappMessageActions[action] {
			return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
		}
		body, err := whatsappMessageBody(action, input)
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/" + providers.JSEncode(providers.ProviderStringValue(input["phone_number_id"])) + "/messages", query, body, nil
	}
}

var whatsappMessageActions = map[string]bool{
	"whatsapp.send_message":             true,
	"whatsapp.send_template_message":    true,
	"whatsapp.send_media":               true,
	"whatsapp.send_media_by_id":         true,
	"whatsapp.send_location":            true,
	"whatsapp.send_contacts":            true,
	"whatsapp.send_interactive_buttons": true,
	"whatsapp.send_interactive_list":    true,
}

func whatsappMessageBody(action string, input map[string]any) (map[string]any, error) {
	phoneID := providers.ProviderOptionalString(input, "phone_number_id")
	toNumber := providers.ProviderOptionalString(input, "to_number")
	if phoneID == "" || toNumber == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "phone_number_id and to_number are required.")
	}
	body := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                toNumber,
	}
	setContext := func() {
		if messageID := providers.ProviderOptionalString(input, "reply_to_message_id"); messageID != "" {
			body["context"] = map[string]any{"message_id": messageID}
		}
	}
	switch action {
	case "whatsapp.send_message":
		text := providers.ProviderOptionalString(input, "text")
		if text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "text is required.")
		}
		body["type"] = "text"
		message := map[string]any{"body": text}
		if preview, ok, err := providers.OptionalBool(input, "preview_url"); err == nil && ok {
			message["preview_url"] = preview
		}
		body["text"] = message
		if messageID := providers.ProviderOptionalString(input, "message_id"); messageID != "" {
			body["context"] = map[string]any{"message_id": messageID}
		}
		return body, nil
	case "whatsapp.send_template_message":
		name := providers.ProviderOptionalString(input, "template_name")
		if name == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "template_name is required.")
		}
		template := map[string]any{"name": name}
		if code := providers.ProviderOptionalString(input, "language_code"); code != "" {
			template["language"] = map[string]any{"code": code}
		}
		if components, ok := input["components"]; ok && components != nil {
			template["components"] = components
		}
		body["type"] = "template"
		body["template"] = template
		return body, nil
	case "whatsapp.send_media":
		mediaType := providers.ProviderOptionalString(input, "media_type")
		if mediaType == "" || providers.ProviderOptionalString(input, "link") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "media_type and link are required.")
		}
		media := map[string]any{"link": input["link"]}
		if caption := providers.ProviderOptionalString(input, "caption"); caption != "" {
			media["caption"] = caption
		}
		body["type"] = mediaType
		body[mediaType] = media
		return body, nil
	case "whatsapp.send_media_by_id":
		mediaType := providers.ProviderOptionalString(input, "media_type")
		if mediaType == "" || providers.ProviderOptionalString(input, "media_id") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "media_type and media_id are required.")
		}
		media := map[string]any{"id": input["media_id"]}
		if caption := providers.ProviderOptionalString(input, "caption"); caption != "" {
			media["caption"] = caption
		}
		if filename := providers.ProviderOptionalString(input, "filename"); filename != "" {
			media["filename"] = filename
		}
		body["type"] = mediaType
		body[mediaType] = media
		setContext()
		return body, nil
	case "whatsapp.send_location":
		for _, key := range []string{"latitude", "longitude", "name", "address"} {
			if _, ok := input[key]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
		}
		body["type"] = "location"
		body["location"] = map[string]any{
			"latitude": input["latitude"], "longitude": input["longitude"],
			"name": input["name"], "address": input["address"],
		}
		return body, nil
	case "whatsapp.send_contacts":
		contacts, ok := input["contacts"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contacts is required.")
		}
		body["type"] = "contacts"
		body["contacts"] = contacts
		return body, nil
	case "whatsapp.send_interactive_buttons":
		items, ok := input["buttons"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "buttons is required.")
		}
		buttons := []any{}
		for _, item := range items {
			record := whatsappRecord(item)
			if record == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "buttons must be objects.")
			}
			buttons = append(buttons, map[string]any{
				"type": "reply",
				"reply": map[string]any{
					"id":    providers.ProviderStringValue(record["id"]),
					"title": providers.ProviderStringValue(record["title"]),
				},
			})
		}
		interactive := map[string]any{
			"type":   "button",
			"body":   map[string]any{"text": input["body_text"]},
			"action": map[string]any{"buttons": buttons},
		}
		whatsappSetInteractiveExtras(interactive, input)
		body["type"] = "interactive"
		body["interactive"] = interactive
		setContext()
		return body, nil
	case "whatsapp.send_interactive_list":
		sections, ok := input["sections"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sections is required.")
		}
		if providers.ProviderOptionalString(input, "body_text") == "" || providers.ProviderOptionalString(input, "button_text") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "body_text and button_text are required.")
		}
		interactive := map[string]any{
			"type": "list",
			"body": map[string]any{"text": input["body_text"]},
			"action": map[string]any{
				"button":   input["button_text"],
				"sections": sections,
			},
		}
		whatsappSetInteractiveExtras(interactive, input)
		body["type"] = "interactive"
		body["interactive"] = interactive
		setContext()
		return body, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func whatsappSetInteractiveExtras(interactive map[string]any, input map[string]any) {
	if header := providers.ProviderOptionalString(input, "header_text"); header != "" {
		interactive["header"] = map[string]any{"type": "text", "text": header}
	}
	if footer := providers.ProviderOptionalString(input, "footer_text"); footer != "" {
		interactive["footer"] = map[string]any{"text": footer}
	}
}

func (e *whatsappExecutor) uploadMedia(
	ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string, req contract.ExecuteRequest,
) (any, error) {
	phoneID := providers.ProviderOptionalString(input, "phone_number_id")
	if phoneID == "" || providers.ProviderOptionalString(input, "media_type") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "phone_number_id and media_type are required.")
	}
	file, ok := input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
	}
	fileID, err := providers.ProviderInputString(file, "fileId")
	if err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(fileID, 10, 64)
	if err != nil || id < 1 || e.readTransit == nil || req.Token == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file.fileId must be a positive transit file id.")
	}
	record, content, err := e.readTransit(ctx, req.Token, id)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Unable to read transit file: %s.", err)
	}
	name := providers.ProviderOptionalString(file, "name")
	if name == "" && record != nil {
		name = record.Filename
	}
	if name == "" {
		name = "upload"
	}
	mimeType := providers.ProviderOptionalString(file, "mimeType")
	if mimeType == "" && record != nil && record.Mime != nil {
		mimeType = *record.Mime
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	call := providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + "/" + providers.JSEncode(phoneID) + "/media",
		Headers: map[string]string{
			"Authorization": auth.HeaderValue,
		},
		Multipart: &providers.MultipartBody{Parts: []providers.MultipartPart{
			{Name: "messaging_product", Content: []byte("whatsapp")},
			{Name: "type", Content: []byte(mimeType)},
			{Name: "file", FileName: name, ContentType: mimeType, Content: content},
		}},
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(whatsappErrorMessage(value), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsApp returned invalid JSON.")
	}
	uploaded := whatsappRecord(value)
	mediaID := providers.ProviderStringValue(uploaded["id"])
	if mediaID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsApp upload_media response missing id.")
	}
	payload, err := e.call(ctx, http.MethodGet, "/"+providers.JSEncode(mediaID), nil, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	return whatsappNormalizeMediaInfo(payload), nil
}

func (e *whatsappExecutor) analytics(
	ctx context.Context, action string, input map[string]any, credential *whatsappCredential, auth providers.APIKeyAuth, secret string,
) (any, error) {
	wabaID, err := whatsappWabaID(input, credential, action)
	if err != nil {
		return nil, err
	}
	start, end, err := whatsappAnalyticsWindow(input, action)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	var path string
	switch action {
	case "whatsapp.get_message_analytics":
		granularity := providers.ProviderOptionalString(input, "granularity")
		if granularity == "" {
			granularity = "DAY"
		}
		field := "analytics.start(" + start + ").end(" + end + ").granularity(" + granularity + ")" +
			whatsappAnalyticsModifiers(input, "phone_numbers", "product_types", "country_codes")
		query.Set("fields", field)
		path = "/" + providers.JSEncode(wabaID)
	case "whatsapp.get_pricing_analytics":
		granularity := providers.ProviderOptionalString(input, "granularity")
		if granularity == "" {
			granularity = "DAILY"
		}
		field := "pricing_analytics.start(" + start + ").end(" + end + ").granularity(" + granularity + ")" +
			whatsappAnalyticsModifiers(input, "phone_numbers", "country_codes", "metric_types", "pricing_types", "pricing_categories", "dimensions")
		query.Set("fields", field)
		path = "/" + providers.JSEncode(wabaID)
	default:
		templateIDs := whatsappStringArray(input["template_ids"])
		if len(templateIDs) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "template_ids is required.")
		}
		useTimezone, _, err := providers.OptionalBool(input, "use_waba_timezone")
		if err != nil {
			return nil, err
		}
		startValue, endValue := start, end
		if useTimezone {
			startValue, endValue = whatsappCalendarDate(start), whatsappCalendarDate(end)
			if startValue >= endValue {
				return nil, contract.Errorf(contract.ErrInvalidInput, "whatsapp get_template_analytics requires start to be earlier than end.")
			}
		}
		query.Set("start", startValue)
		query.Set("end", endValue)
		query.Set("granularity", "DAILY")
		query.Set("template_ids", "["+strings.Join(templateIDs, ",")+"]")
		if list := whatsappCommaList(input["metric_types"]); list != "" {
			query.Set("metric_types", list)
		}
		whatsappSetQuery(query, input, "product_type", "after")
		if useTimezone {
			query.Set("use_waba_timezone", "true")
		}
		path = "/" + providers.JSEncode(wabaID) + "/template_analytics"
	}
	payload, err := e.call(ctx, http.MethodGet, path, query, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	switch action {
	case "whatsapp.get_message_analytics":
		analytics := whatsappRecord(payload["analytics"])
		if analytics == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsApp analytics response is missing analytics.")
		}
		granularity := providers.ProviderStringValue(analytics["granularity"])
		if granularity == "" {
			granularity = providers.ProviderStringValue(query.Get("fields"))
		}
		return map[string]any{
			"granularity":   granularity,
			"phone_numbers": whatsappStringArray(analytics["phone_numbers"]),
			"country_codes": whatsappStringArray(analytics["country_codes"]),
			"data_points":   whatsappDataPoints(analytics["data_points"], whatsappMessageDataPoint),
		}, nil
	case "whatsapp.get_pricing_analytics":
		analytics := whatsappRecord(payload["pricing_analytics"])
		if analytics == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WhatsApp pricing_analytics response is missing pricing_analytics.")
		}
		return map[string]any{"data_points": whatsappFlattenAnalytics(analytics["data"], whatsappPricingDataPoint)}, nil
	default:
		timezone := ""
		for _, bucket := range whatsappRecordArray(payload["data"]) {
			if zone := providers.ProviderStringValue(bucket["waba_timezone"]); zone != "" {
				timezone = zone
				break
			}
		}
		return map[string]any{
			"waba_timezone": providers.ProviderNullableString(timezone),
			"data_points":   whatsappFlattenAnalytics(payload["data"], whatsappTemplateDataPoint),
			"paging":        whatsappPaging(payload["paging"]),
		}, nil
	}
}

func whatsappAnalyticsWindow(input map[string]any, action string) (string, string, error) {
	end := int64(time.Now().Unix())
	if value, ok, err := providers.ProviderOptionalInt(input, "end"); err == nil && ok {
		end = int64(value)
	} else if err != nil {
		return "", "", err
	}
	start := end - whatsappWindowSeconds
	if value, ok, err := providers.ProviderOptionalInt(input, "start"); err == nil && ok {
		start = int64(value)
	} else if err != nil {
		return "", "", err
	}
	if start >= end {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "whatsapp %s requires start to be earlier than end.", action)
	}
	return strconv.FormatInt(start, 10), strconv.FormatInt(end, 10), nil
}

func whatsappCalendarDate(value string) string {
	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return value
	}
	return time.Unix(number, 0).UTC().Format("2006-01-02")
}

func whatsappAnalyticsModifiers(input map[string]any, keys ...string) string {
	var out strings.Builder
	for _, key := range keys {
		if list := whatsappCommaList(input[key]); list != "" {
			out.WriteString("." + key + "(" + list + ")")
		}
	}
	return out.String()
}

func whatsappCommaList(value any) string {
	return strings.Join(whatsappStringArray(value), ",")
}

func whatsappStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		if text, ok := value.(string); ok && text != "" {
			return []string{text}
		}
		return nil
	}
	result := []string{}
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			result = append(result, text)
		}
	}
	return result
}

func whatsappSetQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := providers.ProviderStringValue(input[key]); value != "" {
			query.Set(key, value)
		}
	}
}

func whatsappWabaID(input map[string]any, credential *whatsappCredential, action string) (string, error) {
	if wabaID := providers.ProviderOptionalString(input, "waba_id"); wabaID != "" {
		return wabaID, nil
	}
	if credential.WabaID != "" {
		return credential.WabaID, nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "whatsapp %s requires waba_id. Set the provider wabaId extra field or pass waba_id in the action input.", action)
}

func whatsappRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func whatsappRecordArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := []map[string]any{}
	for _, item := range items {
		if record := whatsappRecord(item); record != nil {
			result = append(result, record)
		}
	}
	return result
}

func whatsappCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		if value != nil && value != "" {
			out[key] = value
		}
	}
	return out
}

func whatsappPaging(value any) any {
	record := whatsappRecord(value)
	if record == nil {
		return nil
	}
	next := providers.ProviderStringValue(record["next"])
	cursors := whatsappRecord(record["cursors"])
	result := map[string]any{
		"previous": providers.ProviderNullableString(record["previous"]),
		"next":     providers.ProviderNullableString(next),
		"hasMore":  next != "",
	}
	if cursors != nil {
		result["cursors"] = whatsappCompact(map[string]any{
			"before": providers.ProviderStringValue(cursors["before"]),
			"after":  providers.ProviderStringValue(cursors["after"]),
		})
	}
	return result
}

func whatsappDataPoints(value any, normalize func(map[string]any) map[string]any) []any {
	result := []any{}
	for _, item := range whatsappRecordArray(value) {
		result = append(result, normalize(item))
	}
	return result
}

func whatsappFlattenAnalytics(value any, normalize func(map[string]any) map[string]any) []any {
	points := []any{}
	for _, bucket := range whatsappRecordArray(value) {
		points = append(points, whatsappDataPoints(bucket["data_points"], normalize)...)
	}
	return points
}

func whatsappMessageDataPoint(record map[string]any) map[string]any {
	return whatsappCompact(map[string]any{
		"start":     providers.ProviderNullableNumber(record["start"]),
		"end":       providers.ProviderNullableNumber(record["end"]),
		"sent":      providers.ProviderNullableNumber(record["sent"]),
		"delivered": providers.ProviderNullableNumber(record["delivered"]),
	})
}

func whatsappPricingDataPoint(record map[string]any) map[string]any {
	return whatsappCompact(map[string]any{
		"start":            providers.ProviderNullableNumber(record["start"]),
		"end":              providers.ProviderNullableNumber(record["end"]),
		"volume":           providers.ProviderNullableNumber(record["volume"]),
		"cost":             providers.ProviderNullableNumber(record["cost"]),
		"phone_number":     providers.ProviderStringValue(record["phone_number"]),
		"country":          providers.ProviderStringValue(record["country"]),
		"pricing_category": providers.ProviderStringValue(record["pricing_category"]),
		"pricing_type":     providers.ProviderStringValue(record["pricing_type"]),
		"tier":             providers.ProviderStringValue(record["tier"]),
	})
}

func whatsappTemplateDataPoint(record map[string]any) map[string]any {
	clicked := []any{}
	for _, item := range whatsappRecordArray(record["clicked"]) {
		clicked = append(clicked, whatsappCompact(map[string]any{
			"type":           providers.ProviderStringValue(item["type"]),
			"button_content": providers.ProviderStringValue(item["button_content"]),
			"count":          providers.ProviderNullableNumber(item["count"]),
		}))
	}
	cost := []any{}
	for _, item := range whatsappRecordArray(record["cost"]) {
		cost = append(cost, whatsappCompact(map[string]any{
			"type":  providers.ProviderStringValue(item["type"]),
			"value": providers.ProviderNullableNumber(item["value"]),
		}))
	}
	return whatsappCompact(map[string]any{
		"template_id": providers.ProviderStringValue(record["template_id"]),
		"start":       providers.ProviderNullableNumber(record["start"]),
		"end":         providers.ProviderNullableNumber(record["end"]),
		"sent":        providers.ProviderNullableNumber(record["sent"]),
		"delivered":   providers.ProviderNullableNumber(record["delivered"]),
		"read":        providers.ProviderNullableNumber(record["read"]),
		"clicked":     clicked,
		"cost":        cost,
	})
}

func whatsappNormalizePhoneNumber(record map[string]any) map[string]any {
	if record == nil {
		return map[string]any{"id": ""}
	}
	out := whatsappCompact(map[string]any{
		"id":                       record["id"],
		"display_phone_number":     providers.ProviderStringValue(record["display_phone_number"]),
		"verified_name":            providers.ProviderStringValue(record["verified_name"]),
		"quality_rating":           providers.ProviderStringValue(record["quality_rating"]),
		"code_verification_status": providers.ProviderStringValue(record["code_verification_status"]),
		"platform_type":            providers.ProviderStringValue(record["platform_type"]),
		"last_onboarded_time":      providers.ProviderStringValue(record["last_onboarded_time"]),
	})
	if throughput := whatsappRecord(record["throughput"]); throughput != nil {
		out["throughput"] = whatsappCompact(map[string]any{"level": providers.ProviderStringValue(throughput["level"])})
	}
	if webhook := whatsappRecord(record["webhook_configuration"]); webhook != nil {
		out["webhook_configuration"] = whatsappCompact(map[string]any{"application": providers.ProviderStringValue(webhook["application"])})
	}
	return out
}

func whatsappNormalizeBusinessProfile(record map[string]any) map[string]any {
	return whatsappCompact(map[string]any{
		"messaging_product":   providers.ProviderStringValue(record["messaging_product"]),
		"about":               providers.ProviderStringValue(record["about"]),
		"address":             providers.ProviderStringValue(record["address"]),
		"description":         providers.ProviderStringValue(record["description"]),
		"email":               providers.ProviderStringValue(record["email"]),
		"profile_picture_url": providers.ProviderStringValue(record["profile_picture_url"]),
		"websites":            whatsappStringArray(record["websites"]),
		"vertical":            providers.ProviderStringValue(record["vertical"]),
	})
}

func whatsappNormalizeTemplate(record map[string]any) map[string]any {
	components := []any{}
	for _, component := range whatsappRecordArray(record["components"]) {
		buttons := []any{}
		for _, button := range whatsappRecordArray(component["buttons"]) {
			buttons = append(buttons, whatsappCompact(map[string]any{
				"type":         providers.ProviderStringValue(button["type"]),
				"text":         providers.ProviderStringValue(button["text"]),
				"url":          providers.ProviderStringValue(button["url"]),
				"phone_number": providers.ProviderStringValue(button["phone_number"]),
				"example":      whatsappStringArray(button["example"]),
			}))
		}
		components = append(components, whatsappCompact(map[string]any{
			"type":    providers.ProviderStringValue(component["type"]),
			"format":  providers.ProviderStringValue(component["format"]),
			"text":    providers.ProviderStringValue(component["text"]),
			"buttons": buttons,
			"example": providers.ProviderNullableObject(component["example"]),
		}))
	}
	out := map[string]any{
		"id":         providers.ProviderStringValue(record["id"]),
		"name":       providers.ProviderStringValue(record["name"]),
		"status":     providers.ProviderStringValue(record["status"]),
		"category":   providers.ProviderStringValue(record["category"]),
		"language":   providers.ProviderStringValue(record["language"]),
		"components": components,
	}
	for _, key := range []string{"created_time", "updated_time", "quality_rating", "parameter_format", "previous_category", "rejected_reason"} {
		if value := providers.ProviderStringValue(record[key]); value != "" {
			out[key] = value
		}
	}
	if score := whatsappRecord(record["quality_score"]); score != nil {
		out["quality_score"] = whatsappCompact(map[string]any{
			"score": providers.ProviderStringValue(score["score"]),
			"date":  providers.ProviderNullableString(score["date"]),
		})
	}
	return out
}

func whatsappNormalizeMediaInfo(record map[string]any) map[string]any {
	return whatsappCompact(map[string]any{
		"id":                providers.ProviderStringValue(record["id"]),
		"url":               providers.ProviderStringValue(record["url"]),
		"mime_type":         providers.ProviderStringValue(record["mime_type"]),
		"sha256":            providers.ProviderStringValue(record["sha256"]),
		"file_size":         providers.ProviderNullableNumber(record["file_size"]),
		"messaging_product": providers.ProviderStringValue(record["messaging_product"]),
	})
}

func whatsappTransform(action string, payload map[string]any) (any, error) {
	switch action {
	case "whatsapp.get_phone_numbers":
		items := payload["data"]
		if items == nil {
			items = []any{payload}
		}
		phones := []any{}
		for _, item := range whatsappRecordArray(items) {
			phones = append(phones, whatsappNormalizePhoneNumber(item))
		}
		return map[string]any{"phone_numbers": phones, "paging": whatsappPaging(payload["paging"])}, nil
	case "whatsapp.get_phone_number":
		return whatsappNormalizePhoneNumber(payload), nil
	case "whatsapp.get_business_profile":
		records := whatsappRecordArray(payload["data"])
		record := payload
		if len(records) > 0 {
			record = records[0]
		}
		return whatsappNormalizeBusinessProfile(record), nil
	case "whatsapp.get_message_templates":
		items := payload["data"]
		if items == nil {
			items = []any{payload}
		}
		templates := []any{}
		for _, item := range whatsappRecordArray(items) {
			templates = append(templates, whatsappNormalizeTemplate(item))
		}
		return map[string]any{"templates": templates, "paging": whatsappPaging(payload["paging"])}, nil
	case "whatsapp.get_template_status":
		return whatsappNormalizeTemplate(payload), nil
	case "whatsapp.create_message_template":
		return map[string]any{
			"id":       providers.ProviderStringValue(payload["id"]),
			"status":   providers.ProviderStringValue(payload["status"]),
			"category": providers.ProviderStringValue(payload["category"]),
		}, nil
	case "whatsapp.delete_message_template":
		return map[string]any{"success": payload["success"] != false}, nil
	case "whatsapp.get_media_info":
		return whatsappNormalizeMediaInfo(payload), nil
	default:
		contacts := []any{}
		for _, item := range whatsappRecordArray(payload["contacts"]) {
			contacts = append(contacts, map[string]any{
				"input": providers.ProviderStringValue(item["input"]),
				"wa_id": providers.ProviderStringValue(item["wa_id"]),
			})
		}
		messages := []any{}
		for _, item := range whatsappRecordArray(payload["messages"]) {
			messages = append(messages, map[string]any{"id": providers.ProviderStringValue(item["id"])})
		}
		return map[string]any{"contacts": contacts, "messages": messages}, nil
	}
}
