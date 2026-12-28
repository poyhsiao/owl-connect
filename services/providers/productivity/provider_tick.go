package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type tickExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTickExecutor() *tickExecutor {
	return &tickExecutor{client: http.DefaultClient}
}

func (e *tickExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey         string `json:"apiKey"`
		SubscriptionID string `json:"subscriptionId"`
		Email          string `json:"email"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" ||
		strings.TrimSpace(credential.SubscriptionID) == "" ||
		strings.TrimSpace(credential.Email) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Tick Connection credential must be JSON with apiKey, subscriptionId and email.")
	}
	subscriptionID := strings.TrimSpace(credential.SubscriptionID)
	if id, err := strconv.Atoi(subscriptionID); err != nil || id < 1 || strconv.Itoa(id) != subscriptionID {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "subscriptionId must be a positive integer.")
	}
	email := strings.TrimSpace(credential.Email)
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = "https://www.tickspot.com/" + providers.JSEncode(subscriptionID) + "/api/v2"
	}

	spec := providers.RESTSpec{
		Label:   "Tick",
		BaseURL: baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Token token="),
		Headers: map[string]string{"user-agent": "oomol-connect (" + email + ")"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			if action == "tick.list_entries" {
				if strings.TrimSpace(providers.ProviderOptionalString(input, "updatedAt")) == "" &&
					(strings.TrimSpace(providers.ProviderOptionalString(input, "startDate")) == "" ||
						strings.TrimSpace(providers.ProviderOptionalString(input, "endDate")) == "") {
					return contract.Errorf(contract.ErrInvalidInput, "Tick list_entries requires updatedAt or both startDate and endDate.")
				}
			}
			if action == "tick.update_entry" && len(tickEntryBody(input, true)) == 0 {
				return contract.Errorf(contract.ErrInvalidInput, "Tick update_entry requires at least one field to update.")
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action == "tick.update_entry" || action == "tick.create_entry" {
				body := tickEntryBody(input, action == "tick.update_entry")
				if body == nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "Tick entry body is invalid.")
				}
				if action == "tick.update_entry" {
					body["entryId"] = input["entryId"]
				}
				return body, nil
			}
			return input, nil
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			switch action {
			case "tick.list_clients":
				if includeAll, _, err := providers.ProviderOptionalBool(input, "includeAll"); err != nil {
					return "", err
				} else if includeAll {
					return "/clients/all.json", nil
				}
			case "tick.list_projects", "tick.list_tasks", "tick.list_users":
				closed, _, err := providers.ProviderOptionalBool(input, "closed")
				if err != nil {
					return "", err
				}
				deleted, _, err := providers.ProviderOptionalBool(input, "deleted")
				if err != nil {
					return "", err
				}
				path = "/" + strings.TrimSuffix(strings.TrimPrefix(action, "tick.list_"), "s") + "s.json"
				if action == "tick.list_tasks" {
					if projectID, ok, err := providers.ProviderOptionalInt(input, "projectId"); err != nil {
						return "", err
					} else if ok {
						path = fmt.Sprintf("/projects/%d%s", projectID, path)
					}
				}
				if closed || deleted {
					path = strings.TrimSuffix(path, ".json") + "/closed.json"
					if deleted {
						path = strings.TrimSuffix(path, "/closed.json") + "/deleted.json"
					}
				}
				return path, nil
			}
			return path, nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action == "tick.list_entries" {
				query := map[string]string{}
				for key, from := range map[string]string{
					"start_date": "startDate", "end_date": "endDate", "updated_at": "updatedAt",
					"billable": "billable", "billed": "billed",
				} {
					if value, ok := input[from]; ok && value != nil {
						switch typed := value.(type) {
						case bool:
							query[key] = strconv.FormatBool(typed)
						default:
							query[key] = providers.ProviderQueryString(value)
						}
					}
				}
				for key, from := range map[string]string{
					"project_id": "projectId", "task_id": "taskId", "user_id": "userId",
				} {
					if value, ok, err := providers.ProviderOptionalInt(input, from); err == nil && ok {
						query[key] = strconv.Itoa(value)
					}
				}
				return query
			}
			return nil
		},
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			if action == "tick.delete_entry" {
				return map[string]any{"deleted": true}, nil
			}
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tick response must be an object.")
			}
			switch action {
			case "tick.list_clients", "tick.list_projects", "tick.list_tasks", "tick.list_users":
				items, ok := record["results"].([]any)
				if !ok {
					items, ok = record["data"].([]any)
				}
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Tick list response must contain a results array.")
				}
				keys := map[string]string{
					"tick.list_clients": "clients", "tick.list_projects": "projects",
					"tick.list_tasks": "tasks", "tick.list_users": "users",
				}
				return map[string]any{keys[action]: items}, nil
			case "tick.list_entries":
				items, ok := record["results"].([]any)
				if !ok {
					items, ok = record["data"].([]any)
				}
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Tick entries response must contain a results array.")
				}
				return map[string]any{"entries": items}, nil
			default:
				return map[string]any{"entry": record}, nil
			}
		},
		Routes: map[string]providers.RESTRoute{
			"tick.list_clients":  {Path: "/clients.json", Query: []string{"page"}},
			"tick.list_projects": {Path: "/projects.json", Query: []string{"page"}},
			"tick.list_tasks":    {Path: "/tasks.json", Query: []string{"page"}},
			"tick.list_users":    {Path: "/users.json", Query: []string{"page"}},
			"tick.list_entries":  {Path: "/entries.json", Query: []string{"page"}},
			"tick.get_entry":     {Path: "/entries/{id}.json", PathParams: map[string]string{"id": "entryId"}},
			"tick.create_entry":  {Method: http.MethodPost, Path: "/entries.json", Body: []string{"date", "hours", "task_id", "notes", "user_id", "billed"}},
			"tick.update_entry":  {Method: http.MethodPut, Path: "/entries/{id}.json", PathParams: map[string]string{"id": "entryId"}, Body: []string{"date", "hours", "task_id", "notes", "user_id", "billed"}},
			"tick.delete_entry":  {Method: http.MethodDelete, Path: "/entries/{id}.json", PathParams: map[string]string{"id": "entryId"}},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tickEntryBody(input map[string]any, partial bool) map[string]any {
	body := map[string]any{}
	if !partial {
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return nil
		}
		body["date"] = date
	} else if date := strings.TrimSpace(providers.ProviderOptionalString(input, "date")); date != "" {
		body["date"] = date
	}
	hours, hasHours, err := providers.ProviderOptionalNumber(input, "hours")
	if err != nil || (hasHours && hours <= 0) || (!partial && !hasHours) {
		return nil
	}
	if hasHours {
		body["hours"] = hours
	}
	if !partial {
		taskID, err := providers.ProviderPositiveInt(input, "taskId")
		if err != nil {
			return nil
		}
		body["task_id"] = taskID
	} else if value, ok, err := providers.ProviderOptionalInt(input, "taskId"); err != nil {
		return nil
	} else if ok {
		body["task_id"] = value
	}
	if note := strings.TrimSpace(providers.ProviderOptionalString(input, "notes")); note != "" {
		body["notes"] = note
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "userId"); err != nil {
		return nil
	} else if ok {
		body["user_id"] = value
	}
	if value, ok, err := providers.ProviderOptionalBool(input, "billed"); err != nil {
		return nil
	} else if ok {
		body["billed"] = value
	}

	return body
}
