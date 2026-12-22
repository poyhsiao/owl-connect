package marketing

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

const activecampaignValidationPath = "/api/3/users/me"

type activecampaignCredential struct {
	APIURL string `json:"apiUrl"`
}

// activecampaignExecutor implements the ActiveCampaign contact, list and field
// actions against the account's own API URL.
type activecampaignExecutor struct {
	client *http.Client
}

func NewActivecampaignExecutor() *activecampaignExecutor {
	return &activecampaignExecutor{client: http.DefaultClient}
}

func (e *activecampaignExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "activecampaign.get_current_user", "activecampaign.list_contacts", "activecampaign.get_contact",
		"activecampaign.upsert_contact", "activecampaign.list_lists", "activecampaign.list_fields":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "ActiveCampaign", providers.APIKeyHeader("Api-Token", ""))
	if err != nil {
		return nil, err
	}
	apiURL, err := activecampaignAPIURL(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "activecampaign.get_current_user":
		payload, err := e.request(ctx, auth, apiURL, http.MethodGet, activecampaignValidationPath, nil, nil, false)
		if err != nil {
			return nil, err
		}
		user, err := activecampaignNormalizeUser(payload["user"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "activecampaign.list_contacts":
		payload, err := e.request(ctx, auth, apiURL, http.MethodGet, "/api/3/contacts", activecampaignContactQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		items, err := activecampaignRequiredArray(payload["contacts"], "contacts")
		if err != nil {
			return nil, err
		}
		contacts := make([]any, 0, len(items))
		for index, item := range items {
			contact, err := activecampaignNormalizeContact(item, "contacts["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, err
			}
			contacts = append(contacts, contact)
		}
		return map[string]any{"contacts": contacts, "pagination": activecampaignPagination(payload["meta"])}, nil
	case "activecampaign.get_contact":
		contactID, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path := "/api/3/contacts/" + providers.JSEncode(contactID)
		payload, err := e.request(ctx, auth, apiURL, http.MethodGet, path, nil, nil, true)
		if err != nil {
			return nil, err
		}
		contact, err := activecampaignNormalizeContact(payload["contact"], "contact")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": contact}, nil
	case "activecampaign.upsert_contact":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		contact := map[string]any{"email": email}
		for _, name := range []string{"firstName", "lastName", "phone"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				contact[name] = value
			}
		}
		if fieldValues, present, err := activecampaignFieldValueInput(req.Input["fieldValues"]); err != nil {
			return nil, err
		} else if present {
			contact["fieldValues"] = fieldValues
		}
		payload, err := e.request(ctx, auth, apiURL, http.MethodPost, "/api/3/contact/sync", nil, map[string]any{"contact": contact}, false)
		if err != nil {
			return nil, err
		}
		normalized, err := activecampaignNormalizeContact(payload["contact"], "contact")
		if err != nil {
			return nil, err
		}
		return map[string]any{"contact": normalized}, nil
	case "activecampaign.list_lists":
		query := url.Values{}
		activecampaignSetInt(query, "limit", req.Input, "limit")
		activecampaignSetInt(query, "offset", req.Input, "offset")
		if name := providers.ProviderOptionalString(req.Input, "name"); name != "" {
			query.Set("filters[name]", name)
		}
		payload, err := e.request(ctx, auth, apiURL, http.MethodGet, "/api/3/lists", query, nil, false)
		if err != nil {
			return nil, err
		}
		items, err := activecampaignRequiredArray(payload["lists"], "lists")
		if err != nil {
			return nil, err
		}
		lists := make([]any, 0, len(items))
		for index, item := range items {
			list, err := activecampaignNormalizeList(item, "lists["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, err
			}
			lists = append(lists, list)
		}
		return map[string]any{"lists": lists, "pagination": activecampaignPagination(payload["meta"])}, nil
	default:
		query := url.Values{}
		activecampaignSetInt(query, "limit", req.Input, "limit")
		activecampaignSetInt(query, "offset", req.Input, "offset")
		payload, err := e.request(ctx, auth, apiURL, http.MethodGet, "/api/3/fields", query, nil, false)
		if err != nil {
			return nil, err
		}
		items, err := activecampaignRequiredArray(payload["fields"], "fields")
		if err != nil {
			return nil, err
		}
		fields := make([]any, 0, len(items))
		for index, item := range items {
			field, err := activecampaignNormalizeField(item, "fields["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, err
			}
			fields = append(fields, field)
		}
		return map[string]any{"fields": fields}, nil
	}
}

func (e *activecampaignExecutor) request(ctx context.Context, auth providers.APIKeyAuth, apiURL, method, path string, query url.Values, body any, notFoundAsInvalidInput bool) (map[string]any, error) {
	target := strings.TrimRight(apiURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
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
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := map[string]any{}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "activecampaign returned an empty response")
		}
	} else {
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "activecampaign returned invalid JSON")
		}
		if record, ok := value.(map[string]any); ok {
			payload = record
		}
	}

	if status < 200 || status >= 300 {
		return nil, activecampaignError(status, payload, notFoundAsInvalidInput, auth.HeaderValue)
	}

	return payload, nil
}

func activecampaignError(status int, payload map[string]any, notFoundAsInvalidInput bool, secret string) error {
	message := activecampaignErrorMessage(payload)
	if message == "" {
		message = "activecampaign request failed with status " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)

	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusNotFound && notFoundAsInvalidInput:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func activecampaignErrorMessage(payload map[string]any) string {
	if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if text, ok := payload["error"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if errorsObject, ok := payload["errors"].(map[string]any); ok {
		for _, value := range errorsObject {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if errorsArray, ok := payload["errors"].([]any); ok {
		for _, item := range errorsArray {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
			if record, ok := item.(map[string]any); ok {
				for _, key := range []string{"detail", "title", "message"} {
					if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
						return text
					}
				}
			}
		}
	}

	return ""
}

func activecampaignAPIURL(credentials string) (string, error) {
	var credential activecampaignCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ActiveCampaign Connection credential must be JSON with an apiKey.")
	}
	return activecampaignNormalizeAPIURL(credential.APIURL)
}

func activecampaignNormalizeAPIURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ActiveCampaign Connection credential needs an apiUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ActiveCampaign Connection apiUrl must be a valid URL.")
	}
	parsed.Fragment = ""
	parsed.RawQuery = ""
	parsed.User = nil

	pathname := activecampaignTrimTrailingSlash(parsed.Path)
	switch {
	case pathname == "/api/3":
		parsed.Path = "/"
	case strings.HasSuffix(pathname, "/api/3"):
		parsed.Path = pathname[:len(pathname)-len("/api/3")]
		if parsed.Path == "" {
			parsed.Path = "/"
		}
	default:
		parsed.Path = pathname
	}

	normalizedPath := activecampaignTrimTrailingSlash(parsed.Path)
	if normalizedPath == "" || normalizedPath == "/" {
		return parsed.Scheme + "://" + parsed.Host, nil
	}

	return parsed.Scheme + "://" + parsed.Host + normalizedPath, nil
}

func activecampaignTrimTrailingSlash(value string) string {
	end := len(value)
	for end > 1 && value[end-1] == '/' {
		end--
	}

	return value[:end]
}

func activecampaignContactQuery(input map[string]any) url.Values {
	query := url.Values{}
	activecampaignSetInt(query, "limit", input, "limit")
	activecampaignSetInt(query, "offset", input, "offset")
	activecampaignSetString(query, "search", input, "search")
	activecampaignSetString(query, "email_like", input, "emailLike")
	activecampaignSetString(query, "listid", input, "listId")
	activecampaignSetInt(query, "tagid", input, "tagId")
	activecampaignSetInt(query, "segmentid", input, "segmentId")
	activecampaignSetInt(query, "id_greater", input, "idGreater")
	activecampaignSetInt(query, "id_less", input, "idLess")
	activecampaignSetString(query, "filters[created_after]", input, "createdAfter")
	activecampaignSetString(query, "filters[created_before]", input, "createdBefore")
	activecampaignSetString(query, "filters[updated_after]", input, "updatedAfter")
	activecampaignSetString(query, "filters[updated_before]", input, "updatedBefore")
	sortBy := providers.ProviderOptionalString(input, "sortBy")
	sortDirection := providers.ProviderOptionalString(input, "sortDirection")
	if sortBy != "" && sortDirection != "" {
		direction := ""
		switch sortDirection {
		case "asc":
			direction = "ASC"
		case "desc":
			direction = "DESC"
		}
		if direction != "" {
			query.Set("orders["+sortBy+"]", direction)
		}
	}

	return query
}

func activecampaignSetString(query url.Values, name string, input map[string]any, key string) {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		query.Set(name, value)
	}
}

func activecampaignSetInt(query url.Values, name string, input map[string]any, key string) {
	if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
		query.Set(name, strconv.Itoa(value))
	}
}

func activecampaignNormalizeUser(value any) (map[string]any, error) {
	raw, err := activecampaignRequiredObject(value, "user")
	if err != nil {
		return nil, err
	}
	id, err := activecampaignRequireString(raw["id"], "user.id")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":        id,
		"email":     activecampaignNullableString(raw["email"]),
		"firstName": activecampaignNullableString(raw["firstName"]),
		"lastName":  activecampaignNullableString(raw["lastName"]),
		"username":  activecampaignNullableString(raw["username"]),
		"phone":     activecampaignNullableString(raw["phone"]),
		"signature": activecampaignNullableString(raw["signature"]),
		"raw":       raw,
	}, nil
}

func activecampaignNormalizeContact(value any, path string) (map[string]any, error) {
	raw, err := activecampaignRequiredObject(value, path)
	if err != nil {
		return nil, err
	}
	id, err := activecampaignRequireString(raw["id"], path+".id")
	if err != nil {
		return nil, err
	}

	result := map[string]any{
		"id":             id,
		"email":          activecampaignNullableString(raw["email"]),
		"firstName":      activecampaignNullableString(raw["firstName"]),
		"lastName":       activecampaignNullableString(raw["lastName"]),
		"phone":          activecampaignNullableString(raw["phone"]),
		"organizationId": activecampaignNullableString(raw["orgid"]),
		"createdAt":      activecampaignNullableString(raw["cdate"]),
		"updatedAt":      activecampaignNullableString(raw["udate"]),
		"deleted":        activecampaignNullableBoolean(raw["deleted"]),
		"raw":            raw,
	}
	if fieldValues, present := activecampaignOptionalFieldValues(raw["fieldValues"]); present {
		result["fieldValues"] = fieldValues
	}

	return result, nil
}

func activecampaignNormalizeList(value any, path string) (map[string]any, error) {
	raw, err := activecampaignRequiredObject(value, path)
	if err != nil {
		return nil, err
	}
	id, err := activecampaignRequireString(raw["id"], path+".id")
	if err != nil {
		return nil, err
	}
	userID := raw["userid"]
	if userID == nil {
		userID = raw["user"]
	}

	return map[string]any{
		"id":             id,
		"name":           activecampaignNullableString(raw["name"]),
		"userId":         activecampaignNullableString(userID),
		"stringId":       activecampaignNullableString(raw["stringid"]),
		"createdAt":      activecampaignNullableString(raw["cdate"]),
		"updatedAt":      activecampaignNullableString(raw["udate"]),
		"private":        activecampaignNullableBoolean(raw["private"]),
		"senderName":     activecampaignNullableString(raw["sender_name"]),
		"senderUrl":      activecampaignNullableString(raw["sender_url"]),
		"senderReminder": activecampaignNullableString(raw["sender_reminder"]),
		"fullAddress":    activecampaignNullableString(raw["fulladdress"]),
		"raw":            raw,
	}, nil
}

func activecampaignNormalizeField(value any, path string) (map[string]any, error) {
	raw, err := activecampaignRequiredObject(value, path)
	if err != nil {
		return nil, err
	}
	id, err := activecampaignRequireString(raw["id"], path+".id")
	if err != nil {
		return nil, err
	}
	created := raw["created_timestamp"]
	if created == nil {
		created = raw["cdate"]
	}
	updated := raw["updated_timestamp"]
	if updated == nil {
		updated = raw["udate"]
	}

	return map[string]any{
		"id":                 id,
		"title":              activecampaignNullableString(raw["title"]),
		"type":               activecampaignNullableString(raw["type"]),
		"description":        activecampaignNullableString(raw["descript"]),
		"personalizationTag": activecampaignNullableString(raw["perstag"]),
		"createdAt":          activecampaignNullableString(created),
		"updatedAt":          activecampaignNullableString(updated),
		"visible":            activecampaignNullableBoolean(raw["visible"]),
		"required":           activecampaignNullableBoolean(raw["isrequired"]),
		"showInList":         activecampaignNullableBoolean(raw["show_in_list"]),
		"options":            activecampaignLooseObjectArray(raw["options"]),
		"raw":                raw,
	}, nil
}

func activecampaignPagination(value any) map[string]any {
	meta, _ := value.(map[string]any)
	pageInput, _ := meta["page_input"].(map[string]any)

	return map[string]any{
		"total":  activecampaignNullableInteger(meta["total"]),
		"limit":  activecampaignNullableInteger(pageInput["limit"]),
		"offset": activecampaignNullableInteger(pageInput["offset"]),
	}
}

func activecampaignFieldValueInput(value any) ([]any, bool, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, false, nil
	}
	out := make([]any, 0, len(items))
	for index, item := range items {
		path := "fieldValues[" + strconv.Itoa(index) + "]"
		raw, ok := item.(map[string]any)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", path)
		}
		field := providers.ProviderStringValue(raw["field"])
		if strings.TrimSpace(field) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s.field is required.", path)
		}
		fieldValue := providers.ProviderStringValue(raw["value"])
		if strings.TrimSpace(fieldValue) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s.value is required.", path)
		}
		out = append(out, map[string]any{"field": field, "value": fieldValue})
	}

	return out, true, nil
}

func activecampaignOptionalFieldValues(value any) ([]any, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		raw, ok := item.(map[string]any)
		if !ok {
			continue
		}
		field := providers.ProviderStringValue(raw["field"])
		fieldValue := providers.ProviderStringValue(raw["value"])
		if field == "" || fieldValue == "" {
			continue
		}
		out = append(out, map[string]any{"field": field, "value": fieldValue, "raw": raw})
	}

	return out, true
}

func activecampaignLooseObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func activecampaignNullableString(value any) any {
	if value == nil {
		return nil
	}

	return providers.ProviderStringValue(value)
}

func activecampaignNullableBoolean(value any) any {
	if value == nil || value == "" {
		return nil
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		switch typed {
		case "1", "true":
			return true
		case "0", "false":
			return false
		}
	case float64:
		switch typed {
		case 1:
			return true
		case 0:
			return false
		}
	}

	return nil
}

func activecampaignNullableInteger(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	case string:
		if typed == "" {
			return nil
		}
		if parsed, err := strconv.Atoi(typed); err == nil {
			return parsed
		}
	}

	return nil
}

func activecampaignRequiredObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed activecampaign payload: %s", field)
	}

	return record, nil
}

func activecampaignRequiredArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed activecampaign payload: %s", field)
	}

	return items, nil
}

func activecampaignRequireString(value any, field string) (string, error) {
	text := providers.ProviderStringValue(value)
	if strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "malformed activecampaign payload: %s", field)
	}

	return text, nil
}
