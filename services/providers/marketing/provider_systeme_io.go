package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const systemeIoBaseURL = "https://api.systeme.io"

type systemeIoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSystemeIoExecutor() *systemeIoExecutor {
	return &systemeIoExecutor{client: http.DefaultClient, baseURL: systemeIoBaseURL}
}

type systemeIoRoute struct {
	method  string
	path    string
	params  map[string]string
	query   []string
	body    []string
	listKey string
	key     string
	success bool
}

var systemeIoRoutes = map[string]systemeIoRoute{
	"systeme_io.list_contacts":       {path: "/api/contacts", query: []string{"page", "limit"}, listKey: "contacts"},
	"systeme_io.get_contact":         {path: "/api/contacts/{contactId}", params: map[string]string{"contactId": "contactId"}, key: "contact"},
	"systeme_io.create_contact":      {method: http.MethodPost, path: "/api/contacts", body: []string{"email", "firstName", "lastName"}, key: "contact"},
	"systeme_io.update_contact":      {method: http.MethodPatch, path: "/api/contacts/{contactId}", params: map[string]string{"contactId": "contactId"}, body: []string{"email", "firstName", "lastName"}, key: "contact"},
	"systeme_io.delete_contact":      {method: http.MethodDelete, path: "/api/contacts/{contactId}", params: map[string]string{"contactId": "contactId"}, success: true},
	"systeme_io.attach_contact_tag":  {method: http.MethodPost, path: "/api/contacts/{contactId}/tags", params: map[string]string{"contactId": "contactId"}, body: []string{"tagId"}, success: true},
	"systeme_io.detach_contact_tag":  {method: http.MethodDelete, path: "/api/contacts/{contactId}/tags/{tagId}", params: map[string]string{"contactId": "contactId", "tagId": "tagId"}, success: true},
	"systeme_io.list_contact_fields": {path: "/api/contact_fields", listKey: "fields"},
	"systeme_io.list_tags":           {path: "/api/tags", query: []string{"page", "limit"}, listKey: "tags"},
	"systeme_io.get_tag":             {path: "/api/tags/{tagId}", params: map[string]string{"tagId": "tagId"}, key: "tag"},
	"systeme_io.create_tag":          {method: http.MethodPost, path: "/api/tags", body: []string{"name"}, key: "tag"},
	"systeme_io.delete_tag":          {method: http.MethodDelete, path: "/api/tags/{tagId}", params: map[string]string{"tagId": "tagId"}, success: true},
	"systeme_io.update_tag":          {method: http.MethodPut, path: "/api/tags/{tagId}", params: map[string]string{"tagId": "tagId"}, body: []string{"name"}, key: "tag"},
	"systeme_io.list_webhooks":       {path: "/api/webhooks", query: []string{"page", "limit"}, listKey: "webhooks"},
	"systeme_io.get_webhook":         {path: "/api/webhooks/{webhookId}", params: map[string]string{"webhookId": "webhookId"}, key: "webhook"},
	"systeme_io.create_webhook":      {method: http.MethodPost, path: "/api/webhooks", body: []string{"name", "url", "events", "active"}, key: "webhook"},
	"systeme_io.update_webhook":      {method: http.MethodPatch, path: "/api/webhooks/{webhookId}", params: map[string]string{"webhookId": "webhookId"}, body: []string{"name", "url", "events", "active"}, key: "webhook"},
	"systeme_io.delete_webhook":      {method: http.MethodDelete, path: "/api/webhooks/{webhookId}", params: map[string]string{"webhookId": "webhookId"}, success: true},
	"systeme_io.list_courses":        {path: "/api/school/courses", query: []string{"page", "limit"}, listKey: "courses"},
	"systeme_io.list_enrollments":    {path: "/api/school/courses/{courseId}/enrollments", params: map[string]string{"courseId": "courseId"}, query: []string{"page", "limit"}, listKey: "enrollments"},
	"systeme_io.create_enrollment":   {method: http.MethodPost, path: "/api/school/courses/{courseId}/enrollments", params: map[string]string{"courseId": "courseId"}, body: []string{"contactId", "accessType"}, key: "enrollment"},
	"systeme_io.delete_enrollment":   {method: http.MethodDelete, path: "/api/school/courses/{courseId}/enrollments/{enrollmentId}", params: map[string]string{"courseId": "courseId", "enrollmentId": "enrollmentId"}, success: true},
	"systeme_io.list_subscriptions":  {path: "/api/payment/subscriptions", query: []string{"page", "limit"}, listKey: "subscriptions"},
	"systeme_io.cancel_subscription": {method: http.MethodPost, path: "/api/payment/subscriptions/{subscriptionId}/cancel", params: map[string]string{"subscriptionId": "subscriptionId"}, success: true},
}

func (e *systemeIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := systemeIoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "Systeme.io",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("X-Api-Key", ""),
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Systeme.io request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(action string, input map[string]any) error {
			for name := range route.params {
				if _, err := providers.ProviderInputString(input, name); err != nil {
					return err
				}
			}
			switch action {
			case "systeme_io.create_contact":
				_, err := providers.ProviderInputString(input, "email")
				return err
			case "systeme_io.create_tag", "systeme_io.update_tag":
				_, err := providers.ProviderInputString(input, "name")
				return err
			case "systeme_io.create_webhook":
				if _, err := providers.ProviderInputString(input, "name"); err != nil {
					return err
				}
				_, err := providers.ProviderInputString(input, "url")
				return err
			case "systeme_io.attach_contact_tag":
				_, err := providers.ProviderInputString(input, "tagId")
				return err
			case "systeme_io.create_enrollment":
				_, err := providers.ProviderInputString(input, "contactId")
				return err
			}
			return nil
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if route.success {
				return map[string]any{"success": true}, nil
			}
			items, hasMore := systemeIoExtractPayload(payload)
			if route.listKey != "" {
				out := map[string]any{route.listKey: items}
				if hasMore != nil {
					out["hasMore"] = *hasMore
				} else {
					out["hasMore"] = false
				}
				return out, nil
			}
			return map[string]any{route.key: systemeIoNormalizeRecord(payload)}, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range systemeIoRoutes {
		spec.Routes[id] = providers.RESTRoute{
			Method: r.method, Path: r.path, PathParams: r.params, Query: r.query, Body: r.body,
		}
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func systemeIoExtractPayload(payload any) ([]any, *bool) {
	var hasMore *bool
	normalize := func(value any) map[string]any {
		record, ok := value.(map[string]any)
		if !ok {
			return map[string]any{"value": value}
		}
		return record
	}
	if list, ok := payload.([]any); ok {
		items := make([]any, 0, len(list))
		for _, item := range list {
			items = append(items, normalize(item))
		}
		return items, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}, nil
	}
	if value, ok := record["hasMore"].(bool); ok {
		hasMore = &value
	}
	for _, key := range []string{"items", "data", "result", "results"} {
		if list, ok := record[key].([]any); ok {
			items := make([]any, 0, len(list))
			for _, item := range list {
				items = append(items, normalize(item))
			}
			return items, hasMore
		}
	}
	return []any{normalize(record)}, hasMore
}

func systemeIoNormalizeRecord(payload any) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{"value": payload}
	}
	return record
}
