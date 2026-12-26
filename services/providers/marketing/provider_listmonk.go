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

type listmonkExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewListmonkExecutor() *listmonkExecutor {
	return &listmonkExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

type listmonkCredential struct {
	APIKey  string `json:"apiKey"`
	APIUser string `json:"apiUser"`
	BaseURL string `json:"baseUrl"`
}

func (e *listmonkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "listmonk.blocklist_subscribers", "listmonk.cancel_campaign", "listmonk.create_campaign",
		"listmonk.create_list", "listmonk.create_subscriber", "listmonk.delete_campaign",
		"listmonk.delete_subscriber", "listmonk.get_campaign", "listmonk.get_campaign_analytics",
		"listmonk.get_campaign_preview", "listmonk.get_list", "listmonk.get_profile",
		"listmonk.get_running_campaign_stats", "listmonk.get_subscriber", "listmonk.get_template",
		"listmonk.list_campaigns", "listmonk.list_lists", "listmonk.list_subscribers",
		"listmonk.list_templates", "listmonk.manage_subscriber_lists", "listmonk.pause_campaign",
		"listmonk.schedule_campaign", "listmonk.send_campaign_test", "listmonk.start_campaign",
		"listmonk.unschedule_campaign", "listmonk.update_campaign", "listmonk.update_list",
		"listmonk.update_subscriber":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential listmonkCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.APIUser) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The listmonk Connection credential needs apiKey, apiUser and baseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APIUser = strings.TrimSpace(credential.APIUser)
	baseURL, err := listmonkNormalizeBaseURL(credential.BaseURL, e.AllowPrivateNetwork)
	if err != nil {
		return nil, err
	}
	derived := "token " + credential.APIUser + ":" + credential.APIKey
	redact := func(err error) error {
		return providers.ProviderRedactError(
			providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), derived),
			base64.StdEncoding.EncodeToString([]byte(derived)),
		)
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	resultKey := ""
	textResponse := false

	switch req.ActionID {
	case "listmonk.get_profile":
		path, resultKey = "profile", "user"
	case "listmonk.list_subscribers":
		path = "subscribers"
		listmonkQuery(query, req.Input, map[string]string{
			"query": "query", "listIds": "list_id", "subscriptionStatus": "subscription_status",
			"orderBy": "order_by", "order": "order", "page": "page", "perPage": "per_page",
		})
	case "listmonk.get_subscriber", "listmonk.update_subscriber", "listmonk.delete_subscriber":
		id, err := listmonkPositiveID(req.Input, "subscriberId")
		if err != nil {
			return nil, err
		}
		path = "subscribers/" + providers.JSEncode(id)
		switch req.ActionID {
		case "listmonk.get_subscriber":
			resultKey = "subscriber"
		case "listmonk.update_subscriber":
			method = http.MethodPut
			current, err := e.data(ctx, baseURL, derived, redact, http.MethodGet, "subscribers/"+providers.JSEncode(id), nil, nil)
			if err != nil {
				return nil, err
			}
			record := listmonkRecord(current)
			body = map[string]any{
				"email":                    listmonkFirstString(req.Input, "email", record["email"]),
				"name":                     listmonkFirstString(req.Input, "name", record["name"]),
				"status":                   listmonkFirstString(req.Input, "status", record["status"]),
				"lists":                    listmonkFirstIDs(req.Input, "listIds", record["lists"]),
				"attribs":                  listmonkFirstObject(req.Input, "attribs", record["attribs"]),
				"preconfirm_subscriptions": listmonkBool(req.Input["preconfirmSubscriptions"], false),
			}
			resultKey = "subscriber"
		case "listmonk.delete_subscriber":
			method = http.MethodDelete
			resultKey = "deleted"
		}
	case "listmonk.create_subscriber":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path, resultKey = http.MethodPost, "subscribers", "subscriber"
		body = map[string]any{
			"email": email, "name": name,
			"status":                   listmonkDefaultString(req.Input, "status", "enabled"),
			"lists":                    listmonkIDs(req.Input["listIds"]),
			"attribs":                  listmonkObjectOrEmpty(req.Input["attribs"]),
			"preconfirm_subscriptions": listmonkBool(req.Input["preconfirmSubscriptions"], false),
		}
	case "listmonk.manage_subscriber_lists":
		action, err := providers.ProviderInputString(req.Input, "action")
		if err != nil {
			return nil, err
		}
		ids, err := listmonkRequiredIDs(req.Input, "subscriberIds")
		if err != nil {
			return nil, err
		}
		targets, err := listmonkRequiredIDs(req.Input, "targetListIds")
		if err != nil {
			return nil, err
		}
		status := providers.ProviderOptionalString(req.Input, "status")
		if action == "add" && status == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "status is required when action is add.")
		}
		method, path, resultKey = http.MethodPut, "subscribers/lists", "updated"
		body = map[string]any{"ids": ids, "action": action, "target_list_ids": targets, "status": status}
	case "listmonk.blocklist_subscribers":
		ids, err := listmonkRequiredIDs(req.Input, "subscriberIds")
		if err != nil {
			return nil, err
		}
		method, path, resultKey = http.MethodPut, "subscribers/blocklist", "blocklisted"
		body = map[string]any{"ids": ids}
	case "listmonk.list_lists":
		path = "lists"
		listmonkQuery(query, req.Input, map[string]string{
			"query": "query", "status": "status", "tags": "tag", "orderBy": "order_by",
			"order": "order", "page": "page", "perPage": "per_page",
		})
	case "listmonk.get_list":
		id, err := listmonkPositiveID(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path, resultKey = "lists/"+providers.JSEncode(id), "list"
	case "listmonk.create_list":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		listType, err := providers.ProviderInputString(req.Input, "type")
		if err != nil {
			return nil, err
		}
		optin, err := providers.ProviderInputString(req.Input, "optin")
		if err != nil {
			return nil, err
		}
		method, path, resultKey = http.MethodPost, "lists", "list"
		body = map[string]any{
			"name": name, "type": listType, "optin": optin,
			"status":      listmonkStringOrNil(req.Input["status"]),
			"tags":        listmonkStrings(req.Input["tags"]),
			"description": listmonkStringOrNil(req.Input["description"]),
		}
	case "listmonk.update_list":
		id, err := listmonkPositiveID(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		current, err := e.data(ctx, baseURL, derived, redact, http.MethodGet, "lists/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		record := listmonkRecord(current)
		method, path, resultKey = http.MethodPut, "lists/"+providers.JSEncode(id), "list"
		body = map[string]any{
			"name":        listmonkFirstString(req.Input, "name", record["name"]),
			"type":        listmonkStringOrNil(req.Input["type"]),
			"optin":       listmonkStringOrNil(req.Input["optin"]),
			"status":      listmonkStringOrNil(req.Input["status"]),
			"tags":        listmonkFirstStrings(req.Input, "tags", record["tags"]),
			"description": listmonkStringOrNil(req.Input["description"]),
		}
	case "listmonk.list_templates":
		path = "templates"
		query.Set("no_body", listmonkBoolString(listmonkBool(req.Input["noBody"], true)))
	case "listmonk.get_template":
		id, err := listmonkPositiveID(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		path, resultKey = "templates/"+providers.JSEncode(id), "template"
	case "listmonk.list_campaigns":
		path = "campaigns"
		listmonkQuery(query, req.Input, map[string]string{
			"query": "query", "statuses": "status", "tags": "tag", "orderBy": "order_by",
			"order": "order", "page": "page", "perPage": "per_page",
		})
		if _, ok := req.Input["noBody"]; !ok {
			query.Set("no_body", "true")
		}
	case "listmonk.get_campaign":
		id, err := listmonkPositiveID(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		path, resultKey = "campaigns/"+providers.JSEncode(id), "campaign"
		if value, ok := req.Input["noBody"]; ok {
			query.Set("no_body", listmonkBoolString(listmonkBool(value, false)))
		}
	case "listmonk.create_campaign":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		subject, err := providers.ProviderInputString(req.Input, "subject")
		if err != nil {
			return nil, err
		}
		ids, err := listmonkRequiredIDs(req.Input, "listIds")
		if err != nil {
			return nil, err
		}
		method, path, resultKey = http.MethodPost, "campaigns", "campaign"
		body = map[string]any{
			"name": name, "subject": subject, "lists": ids, "type": "regular",
			"from_email":   listmonkStringOrNil(req.Input["fromEmail"]),
			"content_type": listmonkDefaultString(req.Input, "contentType", "richtext"),
			"body":         listmonkDefaultString(req.Input, "body", ""),
			"altbody":      listmonkStringOrNil(req.Input["altbody"]),
			"tags":         listmonkStrings(req.Input["tags"]),
			"send_at":      listmonkSendAt(req.Input["sendAt"]),
			"messenger":    listmonkDefaultString(req.Input, "messenger", "email"),
			"headers":      listmonkObjects(req.Input["headers"]),
		}
		if value, ok := req.Input["templateId"]; ok {
			id, err := listmonkParsePositive(value, "templateId")
			if err != nil {
				return nil, err
			}
			body.(map[string]any)["template_id"] = id
		}
	case "listmonk.update_campaign":
		id, err := listmonkPositiveID(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		current, err := e.data(ctx, baseURL, derived, redact, http.MethodGet, "campaigns/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		record := listmonkRecord(current)
		method, path, resultKey = http.MethodPut, "campaigns/"+providers.JSEncode(id), "campaign"
		body = map[string]any{
			"name": record["name"], "subject": record["subject"], "lists": record["lists"],
			"from_email": record["from_email"], "content_type": record["content_type"],
			"body": record["body"], "altbody": record["altbody"], "messenger": record["messenger"],
			"headers": record["headers"], "template_id": record["template_id"], "tags": record["tags"],
		}
		for inputKey, bodyKey := range map[string]string{
			"name": "name", "subject": "subject", "fromEmail": "from_email", "contentType": "content_type",
			"body": "body", "altbody": "altbody", "tags": "tags",
		} {
			if value, ok := req.Input[inputKey]; ok {
				body.(map[string]any)[bodyKey] = value
			}
		}
		if _, ok := req.Input["listIds"]; ok {
			ids, err := listmonkRequiredIDs(req.Input, "listIds")
			if err != nil {
				return nil, err
			}
			body.(map[string]any)["lists"] = ids
		}
		if value, ok := req.Input["templateId"]; ok {
			id, err := listmonkParsePositive(value, "templateId")
			if err != nil {
				return nil, err
			}
			body.(map[string]any)["template_id"] = id
		}
		if value, ok := req.Input["sendAt"]; ok {
			body.(map[string]any)["send_at"] = listmonkSendAt(value)
		}
	case "listmonk.delete_campaign":
		id, err := listmonkPositiveID(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		method, path, resultKey = http.MethodDelete, "campaigns/"+providers.JSEncode(id), "deleted"
	case "listmonk.get_campaign_preview":
		id, err := listmonkPositiveID(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		path, textResponse, resultKey = "campaigns/"+providers.JSEncode(id)+"/preview", true, "html"
	case "listmonk.send_campaign_test":
		id, err := listmonkPositiveID(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		emails := listmonkStrings(req.Input["emails"])
		if len(emails) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "emails must contain at least one address.")
		}
		current, err := e.data(ctx, baseURL, derived, redact, http.MethodGet, "campaigns/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		record := listmonkRecord(current)
		method, path, resultKey = http.MethodPost, "campaigns/"+providers.JSEncode(id)+"/test", "sent"
		body = map[string]any{
			"name": record["name"], "subject": record["subject"], "lists": record["lists"],
			"from_email": record["from_email"], "content_type": record["content_type"],
			"body": record["body"], "altbody": record["altbody"], "messenger": record["messenger"],
			"headers": record["headers"], "template_id": record["template_id"], "subscribers": emails,
		}
	case "listmonk.schedule_campaign":
		id, err := listmonkPositiveID(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		sendAt := listmonkSendAt(req.Input["sendAt"])
		if sendAt == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sendAt is required.")
		}
		current, err := e.data(ctx, baseURL, derived, redact, http.MethodGet, "campaigns/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		record := listmonkRecord(current)
		status := providers.ProviderOptionalString(record, "status")
		if status != "draft" && status != "paused" && status != "scheduled" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Only draft, paused, or scheduled campaigns can be scheduled.")
		}
		update := map[string]any{
			"name": record["name"], "subject": record["subject"], "lists": record["lists"],
			"from_email": record["from_email"], "content_type": record["content_type"],
			"body": record["body"], "altbody": record["altbody"], "messenger": record["messenger"],
			"headers": record["headers"], "template_id": record["template_id"], "tags": record["tags"],
			"send_at": sendAt,
		}
		updated, err := e.data(ctx, baseURL, derived, redact, http.MethodPut, "campaigns/"+providers.JSEncode(id), nil, update)
		if err != nil {
			return nil, err
		}
		if status == "scheduled" {
			return map[string]any{"campaign": updated}, nil
		}
		resultKey = "campaign"
		body = updated
		method, path = http.MethodPut, "campaigns/"+providers.JSEncode(id)+"/status"
		body.(map[string]any)["status"] = "scheduled"
	case "listmonk.unschedule_campaign", "listmonk.start_campaign", "listmonk.pause_campaign", "listmonk.cancel_campaign":
		id, err := listmonkPositiveID(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		statuses := map[string]string{
			"listmonk.unschedule_campaign": "draft",
			"listmonk.start_campaign":      "running",
			"listmonk.pause_campaign":      "paused",
			"listmonk.cancel_campaign":     "cancelled",
		}
		method, path, resultKey = http.MethodPut, "campaigns/"+providers.JSEncode(id)+"/status", "campaign"
		body = map[string]any{"status": statuses[req.ActionID]}
	case "listmonk.get_running_campaign_stats":
		path = "campaigns/running/stats"
		if value, ok := req.Input["campaignIds"]; ok {
			for _, item := range listmonkAnyList(value) {
				query.Add("campaign_id", providers.ProviderStringValue(item))
			}
		}
	case "listmonk.get_campaign_analytics":
		actionType, err := providers.ProviderInputString(req.Input, "type")
		if err != nil {
			return nil, err
		}
		ids, err := listmonkRequiredIDs(req.Input, "campaignIds")
		if err != nil {
			return nil, err
		}
		from, err := providers.ProviderInputString(req.Input, "from")
		if err != nil {
			return nil, err
		}
		to, err := providers.ProviderInputString(req.Input, "to")
		if err != nil {
			return nil, err
		}
		path = "campaigns/analytics/" + providers.JSEncode(actionType)
		for _, id := range ids {
			query.Add("id", id)
		}
		query.Set("from", from)
		query.Set("to", to)
	}

	target := baseURL + "/api/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{"authorization": derived}, Body: body,
	})
	if err != nil {
		return nil, redact(err)
	}
	if status < 200 || status >= 300 {
		payload, _ := providers.ProviderJSONValue(raw)
		message := providers.ProviderRedactKey(listmonkErrorMessage(payload, status), credential.APIKey)
		message = providers.ProviderRedactKey(message, derived)
		message = providers.ProviderRedactKey(message, base64.StdEncoding.EncodeToString([]byte(derived)))
		return nil, redact(providers.ProviderStatusError(status, message))
	}
	if textResponse {
		return map[string]any{resultKey: string(raw)}, nil
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "listmonk response was not valid JSON.")
	}
	data := listmonkDataValue(payload)
	switch req.ActionID {
	case "listmonk.list_subscribers", "listmonk.list_lists", "listmonk.list_campaigns":
		return listmonkPage(data, strings.TrimPrefix(req.ActionID, "listmonk.list_")), nil
	case "listmonk.list_templates", "listmonk.get_running_campaign_stats":
		key := "templates"
		if req.ActionID == "listmonk.get_running_campaign_stats" {
			key = "stats"
		}
		return map[string]any{key: listmonkArray(data)}, nil
	case "listmonk.get_campaign_analytics":
		return map[string]any{"type": req.Input["type"], "results": listmonkArray(data)}, nil
	case "listmonk.delete_subscriber", "listmonk.delete_campaign",
		"listmonk.manage_subscriber_lists", "listmonk.blocklist_subscribers",
		"listmonk.send_campaign_test":
		return map[string]any{resultKey: true}, nil
	default:
		return map[string]any{resultKey: listmonkRecord(data)}, nil
	}
}

func (e *listmonkExecutor) data(ctx context.Context, baseURL, derived string, redact func(error) error, method, path string, query url.Values, body any) (any, error) {
	target := baseURL + "/api/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{"authorization": derived}, Body: body,
	})
	if err != nil {
		return nil, redact(err)
	}
	if status < 200 || status >= 300 {
		payload, _ := providers.ProviderJSONValue(raw)
		return nil, redact(providers.ProviderStatusError(status, listmonkErrorMessage(payload, status)))
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "listmonk response was not valid JSON.")
	}
	return listmonkDataValue(payload), nil
}

func listmonkNormalizeBaseURL(value string, allowPrivate bool) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The listmonk Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The listmonk Connection baseUrl must be a clean instance root URL.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The listmonk Connection baseUrl must not target a private address.")
		}
	}
	parsed.Path = strings.TrimSuffix(strings.TrimRight(parsed.Path, "/"), "/api")
	parsed.Path = strings.TrimSuffix(parsed.Path, "/admin")
	return strings.TrimRight(parsed.String(), "/"), nil
}

func listmonkDataValue(payload any) any {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	return record["data"]
}

func listmonkRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		return map[string]any{}
	}
	return record
}

func listmonkArray(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}

func listmonkPage(data any, key string) map[string]any {
	record := listmonkRecord(data)
	results := listmonkArray(record["results"])
	return map[string]any{
		key: results, "page": record["page"], "perPage": record["per_page"], "total": record["total"],
	}
}

func listmonkQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value, ok := input[inputKey]
		if !ok || value == nil {
			continue
		}
		for _, item := range listmonkAnyList(value) {
			text := providers.ProviderStringValue(item)
			if text != "" {
				query.Add(queryKey, text)
			}
		}
	}
}

func listmonkAnyList(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case string:
		if typed != "" {
			return []any{typed}
		}
	case float64, int, bool:
		return []any{typed}
	}
	return nil
}

func listmonkPositiveID(input map[string]any, key string) (string, error) {
	value, ok := input[key]
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}
	id, err := listmonkParsePositive(value, key)
	if err != nil {
		return "", err
	}
	return id, nil
}

func listmonkParsePositive(value any, key string) (string, error) {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{"v": value}, "v")
	if !ok || err != nil || number < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return strconv.Itoa(number), nil
}

func listmonkRequiredIDs(input map[string]any, key string) ([]string, error) {
	items := listmonkAnyList(input[key])
	if len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of IDs.", key)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		id, err := listmonkParsePositive(item, key)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func listmonkIDs(value any) []string {
	ids, _ := listmonkRequiredIDs(map[string]any{"ids": value}, "ids")
	if ids == nil {
		return []string{}
	}
	return ids
}

func listmonkFirstIDs(input map[string]any, key string, fallback any) []string {
	if _, ok := input[key]; ok {
		return listmonkIDs(input[key])
	}
	return listmonkIDs(fallback)
}

func listmonkStrings(value any) []string {
	items := listmonkAnyList(value)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text := providers.ProviderStringValue(item); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func listmonkFirstStrings(input map[string]any, key string, fallback any) []string {
	if _, ok := input[key]; ok {
		return listmonkStrings(input[key])
	}
	return listmonkStrings(fallback)
}

func listmonkObjects(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}

func listmonkStringOrNil(value any) any {
	text := providers.ProviderStringValue(value)
	if text == "" {
		return nil
	}
	return text
}

func listmonkDefaultString(input map[string]any, key, fallback string) string {
	if text := providers.ProviderOptionalString(input, key); text != "" {
		return text
	}
	return fallback
}

func listmonkFirstString(input map[string]any, key string, fallback any) any {
	if value, ok := input[key]; ok {
		return value
	}
	return fallback
}

func listmonkObjectOrEmpty(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		return map[string]any{}
	}
	return record
}

func listmonkFirstObject(input map[string]any, key string, fallback any) map[string]any {
	if value, ok := input[key]; ok {
		return listmonkObjectOrEmpty(value)
	}
	return listmonkObjectOrEmpty(fallback)
}

func listmonkBool(value any, fallback bool) bool {
	flag, ok := value.(bool)
	if !ok {
		return fallback
	}
	return flag
}

func listmonkBoolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func listmonkSendAt(value any) any {
	if value == nil {
		return nil
	}
	return value
}

func listmonkErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if message := providers.ProviderOptionalString(record, "message"); message != "" {
			return message
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return ""
}
