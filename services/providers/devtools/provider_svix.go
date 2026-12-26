package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	svixDefaultBaseURL = "https://api.svix.com"
	svixAPIPrefix      = "/api/v1"
)

type svixExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewSvixExecutor() *svixExecutor {
	return &svixExecutor{client: http.DefaultClient, baseURL: svixDefaultBaseURL}
}

type svixRoute struct {
	method  string
	path    string
	params  map[string]string
	query   []string
	body    []string
	listKey string
}

var svixRoutes = map[string]svixRoute{
	"svix.list_event_types": {
		path: "/event-type", query: []string{"limit", "iterator", "order", "include_archived", "with_content"}, listKey: "eventTypes",
	},
	"svix.get_event_type": {path: "/event-type/{event_type_name}", params: map[string]string{"event_type_name": "event_type_name"}, query: []string{"with_content"}},
	"svix.create_event_type": {
		method: http.MethodPost, path: "/event-type",
		body: []string{"name", "description", "archived", "groupName", "featureFlag", "featureFlags", "schemas"},
	},
	"svix.list_applications": {
		path:    "/app",
		query:   []string{"exclude_apps_with_no_endpoints", "exclude_apps_with_disabled_endpoints", "exclude_apps_with_svix_play_endpoints", "limit", "iterator", "order"},
		listKey: "applications",
	},
	"svix.get_application":    {path: "/app/{app_id_or_uid}", params: map[string]string{"app_id_or_uid": "app_id_or_uid"}},
	"svix.create_application": {method: http.MethodPost, path: "/app", body: []string{"name", "uid", "metadata", "throttleRate"}},
	"svix.update_application": {
		method: http.MethodPatch, path: "/app/{app_id_or_uid}", params: map[string]string{"app_id_or_uid": "app_id_or_uid"},
		body: []string{"name", "uid", "metadata", "throttleRate"},
	},
	"svix.delete_application": {method: http.MethodDelete, path: "/app/{app_id_or_uid}", params: map[string]string{"app_id_or_uid": "app_id_or_uid"}},
	"svix.list_endpoints": {
		path: "/app/{app_id_or_uid}/endpoint", params: map[string]string{"app_id_or_uid": "app_id_or_uid"},
		query: []string{"limit", "iterator", "order"}, listKey: "endpoints",
	},
	"svix.get_endpoint": {
		path:   "/app/{app_id_or_uid}/endpoint/{endpoint_id_or_uid}",
		params: map[string]string{"app_id_or_uid": "app_id_or_uid", "endpoint_id_or_uid": "endpoint_id_or_uid"},
	},
	"svix.create_endpoint": {
		method: http.MethodPost, path: "/app/{app_id_or_uid}/endpoint", params: map[string]string{"app_id_or_uid": "app_id_or_uid"},
		body: []string{"url", "uid", "description", "disabled", "channels", "filterTypes", "headers", "metadata", "secret", "throttleRate"},
	},
	"svix.update_endpoint": {
		method: http.MethodPatch, path: "/app/{app_id_or_uid}/endpoint/{endpoint_id_or_uid}",
		params: map[string]string{"app_id_or_uid": "app_id_or_uid", "endpoint_id_or_uid": "endpoint_id_or_uid"},
		body:   []string{"url", "uid", "description", "disabled", "channels", "filterTypes", "headers", "metadata", "throttleRate"},
	},
	"svix.delete_endpoint": {
		method: http.MethodDelete, path: "/app/{app_id_or_uid}/endpoint/{endpoint_id_or_uid}",
		params: map[string]string{"app_id_or_uid": "app_id_or_uid", "endpoint_id_or_uid": "endpoint_id_or_uid"},
	},
	"svix.list_messages": {
		path: "/app/{app_id_or_uid}/msg", params: map[string]string{"app_id_or_uid": "app_id_or_uid"},
		query:   []string{"limit", "iterator", "channel", "before", "after", "with_content", "tag", "event_types"},
		listKey: "messages",
	},
	"svix.get_message": {
		path:   "/app/{app_id_or_uid}/msg/{message_id_or_uid}",
		params: map[string]string{"app_id_or_uid": "app_id_or_uid", "message_id_or_uid": "message_id_or_uid"},
		query:  []string{"with_content"},
	},
	"svix.create_message": {
		method: http.MethodPost, path: "/app/{app_id_or_uid}/msg", params: map[string]string{"app_id_or_uid": "app_id_or_uid"},
		query: []string{"with_content"},
		body:  []string{"eventType", "payload", "channels", "deliverAt", "eventId", "payloadRetentionHours", "payloadRetentionPeriod", "tags"},
	},
}

var svixRegionalBaseURLs = map[string]string{
	"us": "https://api.us.svix.com",
	"eu": "https://api.eu.svix.com",
	"ca": "https://api.ca.svix.com",
	"au": "https://api.au.svix.com",
	"in": "https://api.in.svix.com",
}

func (e *svixExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := svixRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	injection := providers.APIKeyHeader("Authorization", "Bearer ")
	spec := providers.RESTSpec{
		Label:   "Svix",
		BaseURL: svixDefaultBaseURL + svixAPIPrefix,
		Auth:    injection,
		Headers: map[string]string{"accept": "application/json"},
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Svix", injection)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			var credential struct {
				ServerURL string `json:"serverUrl"`
			}
			_ = json.Unmarshal([]byte(credentials), &credential)
			baseURL := svixDefaultBaseURL
			if region := strings.Split(secret, "."); len(region) > 1 {
				if regional, found := svixRegionalBaseURLs[region[1]]; found {
					baseURL = regional
				}
			}
			if strings.TrimSpace(credential.ServerURL) != "" {
				serverURL := strings.TrimRight(strings.TrimSpace(credential.ServerURL), "/")
				serverURL = strings.TrimSuffix(serverURL, svixAPIPrefix)
				baseURL = serverURL
			}
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL + svixAPIPrefix, auth, secret, nil
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusUnauthorized {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if !ok {
				return ""
			}
			switch detail := record["detail"].(type) {
			case string:
				if strings.TrimSpace(detail) != "" {
					return strings.TrimSpace(detail)
				}
			case []any:
				for _, item := range detail {
					if entry, ok := item.(map[string]any); ok {
						if msg, ok := entry["msg"].(string); ok && msg != "" {
							return msg
						}
					} else if msg, ok := item.(string); ok && msg != "" {
						return msg
					}
				}
			}
			if code, ok := record["code"].(string); ok {
				return code
			}
			return "Svix request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(action string, input map[string]any) error {
			for name := range route.params {
				if _, err := providers.ProviderInputString(input, name); err != nil {
					return err
				}
			}
			switch action {
			case "svix.create_event_type":
				if _, err := providers.ProviderInputString(input, "name"); err != nil {
					return err
				}
				_, err := providers.ProviderInputString(input, "description")
				return err
			case "svix.create_application":
				_, err := providers.ProviderInputString(input, "name")
				return err
			case "svix.create_endpoint":
				_, err := providers.ProviderInputString(input, "url")
				return err
			case "svix.create_message":
				if _, err := providers.ProviderInputString(input, "eventType"); err != nil {
					return err
				}
				if _, ok := input["payload"].(map[string]any); !ok {
					return contract.Errorf(contract.ErrInvalidInput, "payload must be an object.")
				}
			}
			return nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if route.method == http.MethodDelete {
				return map[string]any{"success": true}, nil
			}
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Svix response must be an object.")
			}
			if route.listKey != "" {
				data, ok := record["data"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Svix %s response missing data.", route.listKey)
				}
				out := map[string]any{route.listKey: data, "done": record["done"]}
				if iterator, ok := record["iterator"].(string); ok {
					out["iterator"] = iterator
				} else {
					out["iterator"] = nil
				}
				if prev, ok := record["prevIterator"].(string); ok {
					out["prevIterator"] = prev
				} else {
					out["prevIterator"] = nil
				}
				return out, nil
			}
			if route.method == http.MethodDelete {
				return map[string]any{"success": true}, nil
			}
			return record, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range svixRoutes {
		spec.Routes[id] = providers.RESTRoute{
			Method: r.method, Path: r.path, PathParams: r.params, Query: r.query, Body: r.body,
		}
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
