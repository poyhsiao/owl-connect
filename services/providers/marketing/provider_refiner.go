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

const refinerBaseURL = "https://api.refiner.io/v1"

type refinerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRefinerExecutor() *refinerExecutor {
	return &refinerExecutor{client: http.DefaultClient, baseURL: refinerBaseURL}
}

type refinerRoute struct {
	method   string
	path     string
	listKey  string
	required []string
	identity bool
	body     bool
}

var refinerRoutes = map[string]refinerRoute{
	"refiner.get_account_info":            {path: "/account"},
	"refiner.list_contacts":               {path: "/contacts", listKey: "contacts"},
	"refiner.get_contact":                 {path: "/contact", identity: true},
	"refiner.identify_user":               {method: http.MethodPost, path: "/identify-user", body: true},
	"refiner.track_event":                 {method: http.MethodPost, path: "/track-event", required: []string{"eventName"}, body: true},
	"refiner.list_forms":                  {path: "/forms", listKey: "forms"},
	"refiner.list_segments":               {path: "/segments", listKey: "segments"},
	"refiner.list_responses":              {path: "/responses", listKey: "responses"},
	"refiner.tag_response":                {method: http.MethodPost, path: "/responses/tags", required: []string{"responseUuid", "tagName"}, body: true},
	"refiner.get_reporting":               {path: "/reporting", required: []string{"reportType"}},
	"refiner.add_contact_to_segment":      {method: http.MethodPost, path: "/sync-segment", required: []string{"segmentUuid"}, body: true},
	"refiner.remove_contact_from_segment": {method: http.MethodDelete, path: "/sync-segment", required: []string{"segmentUuid"}, body: true},
}

var refinerQueryFields = map[string][]string{
	"refiner.list_contacts":  {"page", "page_cursor", "page_length"},
	"refiner.get_contact":    {"id", "email", "uuid"},
	"refiner.list_forms":     {"uuid", "type", "current_page", "page_length", "show_config", "show_info"},
	"refiner.list_segments":  {"uuid", "current_page", "page_length"},
	"refiner.list_responses": {"current_page", "page_cursor", "page_length", "status", "form_uuid", "contact_uuid", "segment_uuid", "date_range_start", "date_range_end"},
	"refiner.get_reporting":  {"report_type", "question_identifiers", "form_uuids", "segment_uuids", "tag_uuids", "date_range_start", "date_range_end"},
}

// refinerInputQuery maps camelCase action inputs onto Refiner snake_case query fields.
var refinerInputQuery = map[string]string{
	"page":                "page",
	"pageCursor":          "page_cursor",
	"pageLength":          "page_length",
	"currentPage":         "current_page",
	"showConfig":          "show_config",
	"showInfo":            "show_info",
	"formUuid":            "form_uuid",
	"contactUuid":         "contact_uuid",
	"segmentUuid":         "segment_uuid",
	"dateRangeStart":      "date_range_start",
	"dateRangeEnd":        "date_range_end",
	"reportType":          "report_type",
	"questionIdentifiers": "question_identifiers",
	"formUuids":           "form_uuids",
	"segmentUuids":        "segment_uuids",
	"tagUuids":            "tag_uuids",
	"id":                  "id",
	"email":               "email",
	"uuid":                "uuid",
	"type":                "type",
	"status":              "status",
}

var refinerArrayQuery = map[string]bool{
	"question_identifiers": true,
	"form_uuids":           true,
	"segment_uuids":        true,
	"tag_uuids":            true,
}

func (e *refinerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := refinerRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Refiner", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	identifier := refinerIdentifier(input)
	if route.identity && len(identifier) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of id, email, or uuid is required.")
	}

	target := e.baseURL + route.path
	query := url.Values{}
	for _, field := range refinerQueryFields[req.ActionID] {
		refinerAppendQuery(query, field, refinerQueryInput(input, field))
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body {
		body := map[string]any{}
		switch req.ActionID {
		case "refiner.identify_user":
			if traits, ok := input["traits"].(map[string]any); ok {
				for key, value := range traits {
					body[key] = value
				}
			}
			for key, value := range refinerCompactBody(input) {
				body[key] = value
			}
		case "refiner.track_event":
			if attrs, ok := input["eventAttributes"].(map[string]any); ok {
				for key, value := range attrs {
					body[key] = value
				}
			}
			for key, value := range refinerCompactBody(input) {
				body[key] = value
			}
			body["event_name"] = input["eventName"]
		case "refiner.tag_response":
			body["response_uuid"] = input["responseUuid"]
			body["tag_name"] = input["tagName"]
		case "refiner.add_contact_to_segment", "refiner.remove_contact_from_segment":
			body["segment_uuid"] = input["segmentUuid"]
			for key, value := range identifier {
				body[key] = value
			}
		}
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Refiner")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Refiner request completed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	switch {
	case route.listKey != "":
		items, ok := payload["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Refiner response field items must be an array.")
		}
		result := map[string]any{route.listKey: items}
		if pagination, ok := payload["pagination"].(map[string]any); ok {
			result["pagination"] = pagination
		}
		return result, nil
	case req.ActionID == "refiner.get_account_info":
		return map[string]any{"account": payload}, nil
	case req.ActionID == "refiner.get_contact":
		return map[string]any{"contact": payload}, nil
	case req.ActionID == "refiner.get_reporting":
		return map[string]any{"reportType": input["reportType"], "report": payload}, nil
	default:
		return refinerMutationResult(payload), nil
	}
}

func refinerIdentifier(input map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"id", "email", "uuid"} {
		if text, err := providers.ProviderInputString(input, key); err == nil {
			out[key] = text
		}
	}

	return out
}

func refinerCompactBody(input map[string]any) map[string]any {
	body := refinerIdentifier(input)
	if text, err := providers.ProviderInputString(input, "name"); err == nil {
		body["name"] = text
	}
	if account, ok := input["account"].(map[string]any); ok {
		body["account"] = account
	}
	if list, ok := input["segmentUuids"].([]any); ok {
		values := make([]string, 0, len(list))
		for _, item := range list {
			if text, ok := item.(string); ok && text != "" {
				values = append(values, text)
			}
		}
		if len(values) > 0 {
			body["segment_uuids"] = values
		}
	}
	if text, err := providers.ProviderInputString(input, "sessionId"); err == nil {
		body["session_id"] = text
	}
	if text, err := providers.ProviderInputString(input, "receivedAt"); err == nil {
		body["received_at"] = text
	}

	return body
}

func refinerQueryInput(input map[string]any, field string) any {
	if field == "question_identifiers" || field == "form_uuids" || field == "segment_uuids" || field == "tag_uuids" {
		return input[refinerInputField(field)]
	}
	for name, mapped := range refinerInputQuery {
		if mapped == field {
			return input[name]
		}
	}

	return nil
}

func refinerInputField(queryField string) string {
	for name, mapped := range refinerInputQuery {
		if mapped == queryField {
			return name
		}
	}

	return queryField
}

func refinerAppendQuery(query url.Values, field string, value any) {
	if value == nil {
		return
	}
	if refinerArrayQuery[field] {
		items, ok := value.([]any)
		if !ok {
			return
		}
		for _, item := range items {
			if text, ok := item.(string); ok && text != "" {
				query.Add(field+"[]", text)
			}
		}
		return
	}
	switch typed := value.(type) {
	case string:
		if typed != "" {
			query.Set(field, typed)
		}
	case bool:
		query.Set(field, strconv.FormatBool(typed))
	case float64:
		query.Set(field, providers.ProviderStringValue(typed))
	case int:
		query.Set(field, strconv.Itoa(typed))
	}
}

func refinerMutationResult(payload map[string]any) map[string]any {
	message := refinerFirstString(payload, "message", "error", "detail")
	if message == "" {
		message = "Refiner request completed."
	}
	result := map[string]any{"message": message, "raw": payload}
	for outKey, keys := range map[string][]string{
		"uuid":         {"uuid"},
		"contactUuid":  {"contact_uuid", "contactUuid"},
		"segmentUuid":  {"segment_uuid", "segmentUid", "segmentUuid", "segment_uid"},
		"responseUuid": {"response_uuid", "responseUuid"},
	} {
		if text := refinerFirstString(payload, keys...); text != "" {
			result[outKey] = text
		}
	}

	return result
}

func refinerFirstString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}
