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

const rootlyAPIBaseURL = "https://api.rootly.com/v1"

type rootlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRootlyExecutor() *rootlyExecutor {
	return &rootlyExecutor{client: http.DefaultClient, baseURL: rootlyAPIBaseURL}
}

var rootlyActions = map[string]bool{
	"rootly.get_current_user": true,
	"rootly.get_incident":     true,
	"rootly.list_incidents":   true,
	"rootly.list_services":    true,
	"rootly.list_teams":       true,
}

var rootlyIncidentQueryKeys = map[string]string{
	"search": "filter[search]", "kind": "filter[kind]", "status": "filter[status]",
	"private": "filter[private]", "userId": "filter[user_id]", "severity": "filter[severity]",
	"severityId": "filter[severity_id]", "labels": "filter[labels]",
	"serviceIds": "filter[service_ids]", "serviceNames": "filter[service_names]",
	"teamIds": "filter[team_ids]", "teamNames": "filter[team_names]",
	"createdAtGt": "filter[created_at][gt]", "createdAtGte": "filter[created_at][gte]",
	"createdAtLt": "filter[created_at][lt]", "createdAtLte": "filter[created_at][lte]",
	"sort": "sort", "pageAfter": "page[after]", "pageNumber": "page[number]", "pageSize": "page[size]",
}
var rootlyConfigQueryKeys = map[string]string{
	"search": "filter[search]", "name": "filter[name]", "slug": "filter[slug]",
	"externalId": "filter[external_id]", "color": "filter[color]",
	"alertBroadcastEnabled":    "filter[alert_broadcast_enabled]",
	"incidentBroadcastEnabled": "filter[incident_broadcast_enabled]",
	"createdAtGt":              "filter[created_at][gt]", "createdAtGte": "filter[created_at][gte]",
	"createdAtLt": "filter[created_at][lt]", "createdAtLte": "filter[created_at][lte]",
	"sort": "sort", "pageNumber": "page[number]", "pageSize": "page[size]",
}

func (e *rootlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !rootlyActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Rootly", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := "/users/me"
	query := url.Values{}
	list := false
	switch req.ActionID {
	case "rootly.list_incidents":
		path, list = "/incidents", true
		rootlyBuildQuery(query, input, rootlyIncidentQueryKeys)
	case "rootly.get_incident":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/incidents/" + url.PathEscape(id)
		rootlyIncludeQuery(query, input)
	case "rootly.list_services":
		path, list = "/services", true
		rootlyBuildQuery(query, input, rootlyConfigQueryKeys)
	case "rootly.list_teams":
		path, list = "/teams", true
		rootlyBuildQuery(query, input, rootlyConfigQueryKeys)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "content-type": "application/vnd.api+json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Rootly"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := rootlyErrorMessage(payload)
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		if status == http.StatusNotFound {
			if message == "" {
				message = "Rootly resource was not found."
			}
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rootly returned an invalid payload.")
	}
	out := map[string]any{}
	if list {
		data, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rootly list response omitted data.")
		}
		resources := make([]map[string]any, 0, len(data))
		for _, item := range data {
			resource, err := rootlyResource(item)
			if err != nil {
				return nil, err
			}
			resources = append(resources, resource)
		}
		out["resources"] = resources
	} else {
		data := record["data"]
		if data == nil {
			data = record
		}
		resource, err := rootlyResource(data)
		if err != nil {
			return nil, err
		}
		out["resource"] = resource
	}
	if included, ok := record["included"].([]any); ok {
		out["included"] = included
	}
	if links, ok := record["links"].(map[string]any); ok {
		out["links"] = links
	}
	if meta, ok := record["meta"].(map[string]any); ok {
		out["meta"] = meta
	}
	out["raw"] = record
	return out, nil
}

func rootlyErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	errors, _ := record["errors"].([]any)
	for _, item := range errors {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"detail", "title"} {
			if text, ok := entry[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func rootlyResource(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rootly returned an invalid resource.")
	}
	id, _ := record["id"].(string)
	kind, _ := record["type"].(string)
	if id == "" || kind == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rootly resource omitted id and type.")
	}
	out := map[string]any{"id": id, "type": kind}
	for key, field := range map[string]string{"attributes": "attributes", "relationships": "relationships"} {
		if object, ok := record[field].(map[string]any); ok {
			out[key] = object
		} else {
			out[key] = map[string]any{}
		}
	}
	return out, nil
}

func rootlyIncludeQuery(query url.Values, input map[string]any) {
	if items, ok, err := providers.ProviderOptionalStrings(input, "include"); err == nil && ok && len(items) > 0 {
		query.Set("include", strings.Join(items, ","))
	}
}

func rootlyBuildQuery(query url.Values, input map[string]any, keys map[string]string) {
	rootlyIncludeQuery(query, input)
	for inputKey, queryKey := range keys {
		value, exists := input[inputKey]
		if !exists || value == nil {
			continue
		}
		switch typed := value.(type) {
		case bool:
			query.Set(queryKey, strconv.FormatBool(typed))
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(queryKey, typed)
			}
		case int:
			query.Set(queryKey, strconv.Itoa(typed))
		case float64:
			query.Set(queryKey, strconv.FormatFloat(typed, 'f', -1, 64))
		}
	}
}
