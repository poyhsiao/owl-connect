package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pivotalTrackerDefaultBaseURL = "https://www.pivotaltracker.com/services/v5"

type pivotalTrackerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPivotalTrackerExecutor() *pivotalTrackerExecutor {
	return &pivotalTrackerExecutor{client: http.DefaultClient, baseURL: pivotalTrackerDefaultBaseURL}
}

func (e *pivotalTrackerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pivotal Tracker", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pivotal Tracker Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "pivotal_tracker.get_current_user":
		path = "/me"
	case "pivotal_tracker.list_projects":
		path = "/projects"
		query = pivotalTrackerPagination(input)
	case "pivotal_tracker.get_project":
		projectID, err := pivotalTrackerID(input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + url.PathEscape(projectID)
		query = pivotalTrackerFields(input)
	case "pivotal_tracker.list_project_stories":
		projectID, err := pivotalTrackerID(input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + url.PathEscape(projectID) + "/stories"
		query = pivotalTrackerPagination(input)
		pivotalTrackerSetQuery(query, input, "filter", "filter")
		pivotalTrackerSetQuery(query, input, "withState", "with_state")
		pivotalTrackerSetQuery(query, input, "withStoryType", "with_story_type")
	case "pivotal_tracker.get_story":
		projectID, storyID, err := pivotalTrackerStoryPath(input)
		if err != nil {
			return nil, err
		}
		path = "/projects/" + projectID + "/stories/" + storyID
		query = pivotalTrackerFields(input)
	case "pivotal_tracker.create_story":
		projectID, err := pivotalTrackerID(input, "projectId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + url.PathEscape(projectID) + "/stories"
		method = http.MethodPost
		body = map[string]any{"name": name}
		pivotalTrackerSetBodyString(body, input, "storyType", "story_type")
		pivotalTrackerSetBodyString(body, input, "currentState", "current_state")
		pivotalTrackerSetBodyString(body, input, "description", "description")
		for _, field := range []string{"estimate", "requestedById"} {
			if _, ok := input[field]; ok {
				body[fieldsToPivotalTracker(field)] = input[field]
			}
		}
		if _, ok := input["ownerIds"]; ok {
			body["owner_ids"] = input["ownerIds"]
		}
		if labels, ok := input["labelNames"].([]any); ok {
			out := make([]any, 0, len(labels))
			for _, label := range labels {
				if text, ok := label.(string); ok && text != "" {
					out = append(out, map[string]any{"name": text})
				}
			}
			body["labels"] = out
		}
	case "pivotal_tracker.update_story_state":
		projectID, storyID, err := pivotalTrackerStoryPath(input)
		if err != nil {
			return nil, err
		}
		state, err := providers.ProviderInputString(input, "currentState")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + projectID + "/stories/" + storyID
		method, body = http.MethodPut, map[string]any{"current_state": state}
	case "pivotal_tracker.list_story_comments":
		projectID, storyID, err := pivotalTrackerStoryPath(input)
		if err != nil {
			return nil, err
		}
		path = "/projects/" + projectID + "/stories/" + storyID + "/comments"
		query = pivotalTrackerPagination(input)
	case "pivotal_tracker.create_story_comment":
		projectID, storyID, err := pivotalTrackerStoryPath(input)
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + projectID + "/stories/" + storyID + "/comments"
		method, body = http.MethodPost, map[string]any{"text": text}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	var rawBody string
	headers := map[string]string{"accept": "application/json", "X-TrackerToken": secret}
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Pivotal Tracker request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), "/"+strings.TrimPrefix(path, "/"), query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Pivotal Tracker")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pivotal Tracker returned invalid JSON.")
	}
	wrap := func(key string, value any) (any, error) {
		if key == "" {
			return value, nil
		}
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pivotal Tracker %s response must be an array.", key)
		}
		return map[string]any{key: items}, nil
	}
	switch req.ActionID {
	case "pivotal_tracker.get_current_user":
		if _, ok := payload.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pivotal Tracker user response must be an object.")
		}
		return map[string]any{"user": payload}, nil
	case "pivotal_tracker.list_projects":
		return wrap("projects", payload)
	case "pivotal_tracker.get_project":
		return map[string]any{"project": payload}, nil
	case "pivotal_tracker.list_project_stories":
		return wrap("stories", payload)
	case "pivotal_tracker.get_story", "pivotal_tracker.create_story", "pivotal_tracker.update_story_state":
		return map[string]any{"story": payload}, nil
	case "pivotal_tracker.list_story_comments":
		return wrap("comments", payload)
	default:
		return map[string]any{"comment": payload}, nil
	}
}

func fieldsToPivotalTracker(field string) string {
	if field == "requestedById" {
		return "requested_by_id"
	}
	return field
}

func pivotalTrackerID(input map[string]any, field string) (string, error) {
	if value, ok, err := providers.ProviderOptionalNumber(input, field); err == nil && ok {
		return providers.ProviderStringValue(value), nil
	}
	return providers.ProviderInputString(input, field)
}

func pivotalTrackerStoryPath(input map[string]any) (string, string, error) {
	projectID, err := pivotalTrackerID(input, "projectId")
	if err != nil {
		return "", "", err
	}
	storyID, err := pivotalTrackerID(input, "storyId")
	if err != nil {
		return "", "", err
	}
	return url.PathEscape(projectID), url.PathEscape(storyID), nil
}

func pivotalTrackerPagination(input map[string]any) url.Values {
	query := url.Values{}
	for _, field := range []string{"limit", "offset"} {
		if value, ok, err := providers.ProviderOptionalNumber(input, field); err == nil && ok {
			query.Set(field, providers.ProviderStringValue(value))
		}
	}
	pivotalTrackerSetQuery(query, input, "fields", "fields")
	return query
}

func pivotalTrackerFields(input map[string]any) url.Values {
	query := url.Values{}
	pivotalTrackerSetQuery(query, input, "fields", "fields")
	return query
}

func pivotalTrackerSetQuery(query url.Values, input map[string]any, field, name string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		query.Set(name, value)
	}
}

func pivotalTrackerSetBodyString(body, input map[string]any, field, name string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		body[name] = value
	}
}
