package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const getresponseBaseURL = "https://api.getresponse.com/v3"

type getresponseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGetresponseExecutor() *getresponseExecutor {
	return &getresponseExecutor{client: http.DefaultClient, baseURL: getresponseBaseURL}
}

func (e *getresponseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "GetResponse", providers.APIKeyHeader("x-auth-token", "api-key "))
	if err != nil {
		return nil, err
	}
	secret := apiKey.HeaderValue
	rawKey := strings.TrimPrefix(secret, "api-key ")
	headers := map[string]string{"accept": "application/json", "x-auth-token": secret}
	method := http.MethodGet
	var path string
	var query = url.Values{}
	var body any

	switch req.ActionID {
	case "getresponse.list_campaigns":
		path = "/campaigns"
		getresponseSetQuery(query, req.Input, map[string]string{"name": "query[name]"})
		if v, ok := req.Input["isDefault"].(bool); ok {
			query.Set("query[isDefault]", strconv.FormatBool(v))
		}
		getresponseSortPageQuery(query, req.Input)
	case "getresponse.get_campaign":
		id, err := providers.ProviderInputString(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		path = "/campaigns/" + providers.JSEncode(id)
	case "getresponse.create_campaign", "getresponse.update_campaign":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/campaigns"
		body = getresponseCompact(map[string]any{
			"name":         name,
			"languageCode": req.Input["languageCode"],
		})
		if optIn := providers.ProviderOptionalString(req.Input, "apiOptIn"); optIn != "" {
			body.(map[string]any)["optinTypes"] = map[string]any{"api": optIn}
		}
		if req.ActionID == "getresponse.update_campaign" {
			id, err := providers.ProviderInputString(req.Input, "campaignId")
			if err != nil {
				return nil, err
			}
			path += "/" + providers.JSEncode(id)
		}
	case "getresponse.list_contacts":
		path = "/contacts"
		getresponseSetQuery(query, req.Input, map[string]string{
			"email": "query[email]", "name": "query[name]", "campaignId": "query[campaignId]",
			"createdFrom": "query[createdOn][from]", "createdTo": "query[createdOn][to]",
			"changedFrom": "query[changedOn][from]", "changedTo": "query[changedOn][to]",
		})
		if req.Input["exactMatch"] == true {
			query.Set("additionalFlags", "exactMatch")
		}
		getresponseSortPageQuery(query, req.Input)
	case "getresponse.get_contact", "getresponse.update_contact", "getresponse.delete_contact":
		id, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(id)
		switch req.ActionID {
		case "getresponse.update_contact":
			method, body = http.MethodPost, getresponseContactBody(req.Input, false)
		case "getresponse.delete_contact":
			method = http.MethodDelete
		}
	case "getresponse.create_contact":
		method, path = http.MethodPost, "/contacts"
		body, err = getresponseContactBodyChecked(req.Input, true)
		if err != nil {
			return nil, err
		}
	case "getresponse.list_newsletters":
		path = "/newsletters"
		getresponseSetQuery(query, req.Input, map[string]string{
			"name": "query[name]", "subject": "query[subject]", "status": "query[status]",
			"type": "query[type]", "campaignId": "query[campaignId]",
			"createdFrom": "query[createdOn][from]", "createdTo": "query[createdOn][to]",
			"sentFrom": "query[sendOn][from]", "sentTo": "query[sendOn][to]",
		})
		getresponseSortPageQuery(query, req.Input)
	case "getresponse.get_newsletter", "getresponse.get_newsletter_statistics":
		id, err := providers.ProviderInputString(req.Input, "newsletterId")
		if err != nil {
			return nil, err
		}
		path = "/newsletters/" + providers.JSEncode(id)
		if req.ActionID == "getresponse.get_newsletter_statistics" {
			path += "/statistics"
			getresponseSetQuery(query, req.Input, map[string]string{
				"groupBy":     "query[groupBy]",
				"createdFrom": "query[createdOn][from]",
				"createdTo":   "query[createdOn][to]",
			})
			getresponsePageQuery(query, req.Input)
		}
	case "getresponse.list_custom_fields":
		path = "/custom-fields"
		getresponseSetQuery(query, req.Input, map[string]string{"name": "query[name]"})
		if order := providers.ProviderOptionalString(req.Input, "sortOrder"); order != "" {
			query.Set("sort[name]", order)
		}
		getresponsePageQuery(query, req.Input)
	case "getresponse.list_tags":
		path = "/tags"
		getresponseSetQuery(query, req.Input, map[string]string{
			"name":        "query[name]",
			"createdFrom": "query[createdAt][from]",
			"createdTo":   "query[createdAt][to]",
		})
		getresponseSortPageQuery(query, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by getresponse.", req.ActionID)
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: headers, Body: body, ResponseHeader: &responseHeader,
	})
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, secret), rawKey)
	}
	if err != nil {
		return nil, redact(err)
	}
	if status == http.StatusAccepted || status == http.StatusNoContent {
		switch req.ActionID {
		case "getresponse.create_contact":
			return map[string]any{"accepted": true}, nil
		case "getresponse.delete_contact":
			return map[string]any{"deleted": true, "contactId": req.Input["contactId"]}, nil
		}
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, redact(decodeErr)
	}
	if status < 200 || status >= 300 {
		return nil, redact(getresponseError(status, payload))
	}
	pagination := map[string]any{
		"currentPage": getresponseHeaderInt(responseHeader, "CurrentPage"),
		"totalPages":  getresponseHeaderInt(responseHeader, "TotalPages"),
		"totalCount":  getresponseHeaderInt(responseHeader, "TotalCount"),
	}
	switch req.ActionID {
	case "getresponse.list_campaigns", "getresponse.get_campaign", "getresponse.create_campaign", "getresponse.update_campaign":
		if req.ActionID == "getresponse.list_campaigns" {
			return getresponseList(payload, "campaigns", getresponseNormalizeCampaign, pagination)
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetResponse campaign must be an object")
		}
		return map[string]any{"campaign": getresponseNormalizeCampaign(object)}, nil
	case "getresponse.list_contacts", "getresponse.get_contact", "getresponse.update_contact":
		if req.ActionID == "getresponse.list_contacts" {
			return getresponseList(payload, "contacts", getresponseNormalizeContact, pagination)
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetResponse contact must be an object")
		}
		return map[string]any{"contact": getresponseNormalizeContact(object)}, nil
	case "getresponse.create_contact":
		return map[string]any{"accepted": true}, nil
	case "getresponse.delete_contact":
		return map[string]any{"deleted": true, "contactId": req.Input["contactId"]}, nil
	case "getresponse.list_newsletters", "getresponse.get_newsletter":
		if req.ActionID == "getresponse.list_newsletters" {
			return getresponseList(payload, "newsletters", getresponseNormalizeNewsletter, pagination)
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetResponse newsletter must be an object")
		}
		return map[string]any{"newsletter": getresponseNormalizeNewsletter(object)}, nil
	case "getresponse.get_newsletter_statistics":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetResponse newsletter statistics must be an array")
		}
		rows := make([]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetResponse statistic row must be an object")
			}
			rows = append(rows, getresponseCompact(map[string]any{
				"timeInterval":       getresponseNullableString(object, "timeInterval"),
				"sent":               object["sent"],
				"totalOpened":        object["totalOpened"],
				"totalHumanOpened":   object["totalHumanOpened"],
				"uniqueOpened":       object["uniqueOpened"],
				"uniqueHumanOpened":  object["uniqueHumanOpened"],
				"totalClicked":       object["totalClicked"],
				"totalHumanClicked":  object["totalHumanClicked"],
				"uniqueClicked":      object["uniqueClicked"],
				"uniqueHumanClicked": object["uniqueHumanClicked"],
				"goals":              object["goals"],
				"uniqueGoals":        object["uniqueGoals"],
				"forwarded":          object["forwarded"],
				"unsubscribed":       object["unsubscribed"],
				"bounced":            object["bounced"],
				"complaints":         object["complaints"],
				"raw":                object,
			}))
		}
		return map[string]any{"statistics": rows, "pagination": pagination}, nil
	case "getresponse.list_custom_fields":
		return getresponseList(payload, "customFields", func(object map[string]any) map[string]any {
			return map[string]any{
				"customFieldId": object["customFieldId"], "name": object["name"],
				"type": getresponseNullableString(object, "type"), "format": getresponseNullableString(object, "format"),
				"raw": object,
			}
		}, pagination)
	case "getresponse.list_tags":
		return getresponseList(payload, "tags", func(object map[string]any) map[string]any {
			return map[string]any{
				"tagId": object["tagId"], "name": object["name"],
				"createdAt": getresponseNullableString(object, "createdAt"), "raw": object,
			}
		}, pagination)
	}
	return payload, nil
}

func getresponseList(payload any, key string, normalize func(map[string]any) map[string]any, pagination map[string]any) (map[string]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetResponse "+key+" must be an array")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GetResponse "+key+" item must be an object")
		}
		out = append(out, normalize(object))
	}
	return map[string]any{key: out, "pagination": pagination}, nil
}

func getresponseContactBodyChecked(input map[string]any, requireIdentity bool) (map[string]any, error) {
	email := providers.ProviderOptionalString(input, "email")
	campaignID := providers.ProviderOptionalString(input, "campaignId")
	if requireIdentity && (email == "" || campaignID == "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "email and campaignId are required.")
	}
	tags, err := getresponseContactTags(input["tags"])
	if err != nil {
		return nil, err
	}
	customFields, err := getresponseContactCustomFields(input["customFields"])
	if err != nil {
		return nil, err
	}
	body := getresponseCompact(map[string]any{
		"email": email,
		"name":  providers.ProviderOptionalString(input, "name"),
	})
	if campaignID != "" {
		body["campaign"] = map[string]any{"campaignId": campaignID}
	}
	if requireIdentity {
		if ip := providers.ProviderOptionalString(input, "ipAddress"); ip != "" {
			body["ipAddress"] = ip
		}
	} else {
		if note, ok := input["note"]; ok && note != nil {
			body["note"] = note
		}
		if day, ok := input["dayOfCycle"]; ok && day != nil {
			body["dayOfCycle"] = day
		}
		if scoring, ok := input["scoring"]; ok && scoring != nil {
			body["scoring"] = scoring
		}
	}
	if tags != nil {
		body["tags"] = tags
	}
	if customFields != nil {
		body["customFieldValues"] = customFields
	}
	return body, nil
}

func getresponseContactBody(input map[string]any, requireIdentity bool) map[string]any {
	body, _ := getresponseContactBodyChecked(input, requireIdentity)
	return body
}

func getresponseContactTags(value any) ([]any, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contact tag must be an object.")
		}
		tagID, err := providers.ProviderInputString(object, "tagId")
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"tagId": tagID})
	}
	return out, nil
}

func getresponseContactCustomFields(value any) ([]any, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "customFields must be an array.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contact custom field must be an object.")
		}
		id, err := providers.ProviderInputString(object, "customFieldId")
		if err != nil {
			return nil, err
		}
		values, ok := object["values"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "custom field values must be an array.")
		}
		out = append(out, map[string]any{"customFieldId": id, "value": values})
	}
	return out, nil
}

func getresponseSetQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func getresponseSortPageQuery(query url.Values, input map[string]any) {
	if sortBy := providers.ProviderOptionalString(input, "sortBy"); sortBy != "" {
		if order := providers.ProviderOptionalString(input, "sortOrder"); order != "" {
			query.Set("sort["+sortBy+"]", order)
		}
	}
	getresponsePageQuery(query, input)
}

func getresponsePageQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"page", "perPage"} {
		if v, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			query.Set(key, strconv.Itoa(v))
		}
	}
}

func getresponseCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func getresponseNormalizeCampaign(object map[string]any) map[string]any {
	return map[string]any{
		"campaignId":   object["campaignId"],
		"name":         object["name"],
		"languageCode": getresponseNullableString(object, "languageCode"),
		"isDefault":    object["isDefault"] == true || object["isDefault"] == "true" || object["isDefault"] == "1",
		"createdOn":    getresponseNullableString(object, "createdOn"),
		"raw":          object,
	}
}

func getresponseNormalizeContact(object map[string]any) map[string]any {
	return map[string]any{
		"contactId": object["contactId"],
		"email":     object["email"],
		"name":      getresponseNullableString(object, "name"),
		"campaign":  getresponseCampaignRef(object["campaign"]),
		"origin":    getresponseNullableString(object, "origin"),
		"createdOn": getresponseNullableString(object, "createdOn"),
		"changedOn": getresponseNullableString(object, "changedOn"),
		"raw":       object,
	}
}

func getresponseNormalizeNewsletter(object map[string]any) map[string]any {
	safe := getresponseRedactNewsletter(object)
	return map[string]any{
		"newsletterId": safe["newsletterId"],
		"name":         getresponseNullableString(safe, "name"),
		"subject":      getresponseNullableString(safe, "subject"),
		"type":         getresponseNullableString(safe, "type"),
		"status":       getresponseNullableString(safe, "status"),
		"campaign":     getresponseCampaignRef(safe["campaign"]),
		"sendOn":       getresponseNullableString(safe, "sendOn"),
		"createdOn":    getresponseNullableString(safe, "createdOn"),
		"raw":          safe,
	}
}

func getresponseRedactNewsletter(object map[string]any) map[string]any {
	settings, ok := object["sendSettings"].(map[string]any)
	if !ok {
		return object
	}
	lexpad, ok := settings["externalLexpad"].(map[string]any)
	if !ok {
		return object
	}
	if _, exists := lexpad["dataSourceToken"]; !exists {
		return object
	}
	safeLexpad := make(map[string]any, len(lexpad))
	for key, value := range lexpad {
		if key != "dataSourceToken" {
			safeLexpad[key] = value
		}
	}
	safeSettings := make(map[string]any, len(settings))
	for key, value := range settings {
		safeSettings[key] = value
	}
	safeSettings["externalLexpad"] = safeLexpad
	safe := make(map[string]any, len(object))
	for key, value := range object {
		safe[key] = value
	}
	safe["sendSettings"] = safeSettings
	return safe
}

func getresponseCampaignRef(value any) any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return map[string]any{"campaignId": object["campaignId"], "name": getresponseNullableString(object, "name")}
}

func getresponseNullableString(object map[string]any, key string) any {
	if text, ok := object[key].(string); ok {
		return text
	}
	return nil
}

func getresponseHeaderInt(header http.Header, name string) any {
	value := header.Get(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return nil
	}
	return float64(parsed)
}

func getresponseError(status int, payload any) error {
	object, _ := payload.(map[string]any)
	message := "GetResponse request failed"
	for _, key := range []string{"message", "codeDescription", "error"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	code, _ := object["code"].(float64)
	if status == http.StatusTooManyRequests || code == 1016 {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || (status == http.StatusForbidden && code == 1014) {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return providers.ProviderStatusError(status, message)
	}
	return providers.ProviderStatusError(status, message)
}
