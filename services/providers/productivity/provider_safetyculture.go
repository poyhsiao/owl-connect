package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const safetycultureAPIBaseURL = "https://api.safetyculture.io"

type safetycultureExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSafetycultureExecutor() *safetycultureExecutor {
	return &safetycultureExecutor{client: http.DefaultClient, baseURL: safetycultureAPIBaseURL}
}

func (e *safetycultureExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SafetyCulture", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "safetyculture.search_inspections":
		path = "/audits/search"
		for inputKey, queryKey := range map[string]string{
			"fields": "field", "templateIds": "template",
		} {
			if items, ok, err := providers.ProviderOptionalStrings(input, inputKey); err != nil {
				return nil, err
			} else if ok {
				for _, item := range items {
					query.Add(queryKey, item)
				}
			}
		}
		for _, key := range []string{"order", "modifiedAfter", "modifiedBefore", "archived", "completed", "owner"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
	case "safetyculture.get_inspection":
		id, err := providers.ProviderInputString(input, "inspectionId")
		if err != nil {
			return nil, err
		}
		path = "/inspections/v1/inspections/" + url.PathEscape(id)
	case "safetyculture.list_actions":
		method, path = http.MethodPost, "/tasks/v1/actions/list"
		body = safetyculturePick(input, map[string]string{
			"pageSize": "page_size", "pageToken": "page_token", "inspectionId": "inspection_id",
			"offset": "offset", "sortField": "sort_field", "sortDirection": "sort_direction",
			"withoutCount": "without_count", "taskFilters": "task_filters",
		})
	case "safetyculture.get_action":
		id, err := providers.ProviderInputString(input, "actionId")
		if err != nil {
			return nil, err
		}
		path = "/tasks/v1/actions/" + url.PathEscape(id)
	case "safetyculture.create_action":
		method, path = http.MethodPost, "/tasks/v1/actions"
		if _, err := providers.ProviderInputString(input, "title"); err != nil {
			return nil, err
		}
		body = safetyculturePick(input, map[string]string{
			"taskId": "task_id", "title": "title", "description": "description",
			"collaborators": "collaborators", "priorityId": "priority_id", "statusId": "status_id",
			"createdAt": "created_at", "dueAt": "due_at", "inspectionId": "inspection_id",
			"inspectionItemId": "inspection_item_id", "templateId": "template_id", "siteId": "site_id",
			"references": "references", "assetId": "asset_id", "labelIds": "label_ids",
			"type": "type", "fieldValues": "field_values", "templateIds": "template_ids",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "SafetyCulture"), secret)
	}
	record, err := providers.ProviderJSONObject(raw, "SafetyCulture")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "safetyculture.search_inspections":
		count, _ := providers.ProviderInteger(record["count"])
		total, _ := providers.ProviderInteger(record["total"])
		audits, _ := record["audits"].([]any)
		return map[string]any{"count": count, "total": total, "inspections": audits, "raw": record}, nil
	case "safetyculture.get_inspection":
		inspection := record["inspection"]
		if inspection == nil {
			inspection = record
		}
		return map[string]any{"inspection": inspection, "raw": record}, nil
	case "safetyculture.list_actions":
		actions, _ := record["actions"].([]any)
		total, _ := providers.ProviderInteger(record["total"])
		token, _ := record["next_page_token"].(string)
		return map[string]any{"actions": actions, "nextPageToken": token, "total": total, "raw": record}, nil
	case "safetyculture.get_action":
		action, _ := record["action"].(map[string]any)
		if action == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SafetyCulture response is missing action.")
		}
		return map[string]any{"action": action, "readOnly": record["read_only"], "raw": record}, nil
	default:
		id, _ := record["action_id"].(string)
		if id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SafetyCulture response omitted action_id.")
		}
		return map[string]any{"actionId": id, "raw": record}, nil
	}
}

func safetyculturePick(input map[string]any, mapping map[string]string) map[string]any {
	body := map[string]any{}
	for from, to := range mapping {
		if value, ok := input[from]; ok && value != nil {
			switch typed := value.(type) {
			case string:
				if strings.TrimSpace(typed) == "" {
					continue
				}
			}
			body[to] = value
		}
	}
	return body
}
