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

const lokaliseDefaultBaseURL = "https://api.lokalise.com/api2"

// lokaliseExecutor implements Lokalise project, key, and translation actions.
type lokaliseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLokaliseExecutor() *lokaliseExecutor {
	return &lokaliseExecutor{client: http.DefaultClient, baseURL: lokaliseDefaultBaseURL}
}

func (e *lokaliseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lokalise", providers.APIKeyHeader("x-api-token", ""))
	if err != nil {
		return nil, err
	}

	method, path, query, body, err := lokaliseRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, lokaliseErrorMessage(raw, status)), secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Lokalise")
	if err != nil {
		return nil, err
	}
	totalCount := lokaliseTotalCount(responseHeader)
	out := lokaliseShapeResponse(req.ActionID, req.Input, object, totalCount)
	if out == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Lokalise returned an invalid response.")
	}

	return out, nil
}

func lokaliseRequestSpec(action string, input map[string]any) (string, string, url.Values, any, error) {
	query := url.Values{}
	method := http.MethodGet
	var body any
	path := ""
	switch action {
	case "lokalise.list_projects":
		path = "/projects"
		lokaliseCopyQuery(query, input, "filter_team_id", "filter_names", "include_statistics", "include_settings", "limit", "page")
	case "lokalise.get_project":
		id, err := providers.ProviderInputString(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/projects/" + providers.JSEncode(id)
	case "lokalise.list_project_languages":
		id, err := providers.ProviderInputString(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/projects/" + providers.JSEncode(id) + "/languages"
		lokaliseCopyQuery(query, input, "limit", "page")
	case "lokalise.list_keys":
		id, err := providers.ProviderInputString(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		if filter := providers.ProviderOptionalString(input, "filter_archived"); filter != "" && filter != "exclude" && filter != "include" && filter != "only" {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "filter_archived must be exclude, include, or only.")
		}
		path = "/projects/" + providers.JSEncode(id) + "/keys"
		lokaliseCopyQuery(query, input, "disable_references", "include_comments", "include_screenshots", "include_translations",
			"filter_translation_lang_ids", "filter_tags", "filter_filenames", "filter_keys", "filter_key_ids",
			"filter_platforms", "filter_untranslated", "filter_qa_issues", "filter_archived", "limit", "page")
	case "lokalise.create_keys":
		id, err := providers.ProviderInputString(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		if _, ok := input["keys"].([]any); !ok {
			return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "keys must be an array.")
		}
		path = "/projects/" + providers.JSEncode(id) + "/keys"
		method = http.MethodPost
		body = lokalisePickBody(input, "keys", "use_automations")
	case "lokalise.get_key", "lokalise.update_key", "lokalise.delete_key":
		id, keyID, err := lokaliseProjectAndID(input, "key_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/projects/" + providers.JSEncode(id) + "/keys/" + strconv.Itoa(keyID)
		switch action {
		case "lokalise.get_key":
			lokaliseCopyQuery(query, input, "disable_references")
		case "lokalise.update_key":
			method = http.MethodPut
			body = lokalisePickBody(input, "key_name", "description", "platforms", "filenames", "tags", "merge_tags",
				"is_plural", "plural_name", "is_hidden", "is_archived", "context", "char_limit", "custom_attributes")
		default:
			method = http.MethodDelete
		}
	case "lokalise.list_translations":
		id, err := providers.ProviderInputString(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/projects/" + providers.JSEncode(id) + "/translations"
		lokaliseCopyQuery(query, input, "disable_references", "filter_lang_id", "filter_is_reviewed", "filter_unverified",
			"filter_untranslated", "filter_qa_issues", "filter_active_task_id", "limit", "page")
	case "lokalise.get_translation", "lokalise.update_translation":
		id, translationID, err := lokaliseProjectAndID(input, "translation_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/projects/" + providers.JSEncode(id) + "/translations/" + strconv.Itoa(translationID)
		if action == "lokalise.get_translation" {
			lokaliseCopyQuery(query, input, "disable_references")
		} else {
			if _, present := input["translation"]; !present {
				return "", "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "translation is required.")
			}
			method = http.MethodPut
			body = lokalisePickBody(input, "translation", "is_unverified", "is_reviewed", "custom_translation_status_ids")
		}
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}

	return method, path, query, body, nil
}

func lokaliseProjectAndID(input map[string]any, idKey string) (string, int, error) {
	projectID, err := providers.ProviderInputString(input, "project_id")
	if err != nil {
		return "", 0, err
	}
	id, ok, err := providers.ProviderOptionalInt(input, idKey)
	if err != nil || !ok {
		return "", 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", idKey)
	}

	return projectID, id, nil
}

func lokaliseCopyQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		switch typed := value.(type) {
		case bool:
			if typed {
				query.Set(key, "1")
			} else {
				query.Set(key, "0")
			}
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case int:
			query.Set(key, strconv.Itoa(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case []any:
			if text := providers.ProviderStringListQuery(value); text != "" {
				query.Set(key, text)
			}
		}
	}
}

func lokalisePickBody(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, present := input[key]; present && value != nil {
			out[key] = value
		}
	}

	return out
}

func lokaliseTotalCount(headers http.Header) any {
	text := headers.Get("x-total-count")
	if text == "" {
		text = headers.Get("x-pagination-total-count")
	}
	count, err := strconv.Atoi(text)
	if err != nil || count < 0 {
		return nil
	}

	return count
}

func lokaliseShapeResponse(action string, input map[string]any, object map[string]any, totalCount any) map[string]any {
	projectID := providers.ProviderOptionalString(input, "project_id")
	projectFromResponse := providers.ProviderStringOrEmpty(object["project_id"])
	if projectFromResponse != "" {
		projectID = projectFromResponse
	}
	switch action {
	case "lokalise.list_projects":
		projects, ok := object["projects"].([]any)
		if !ok {
			return nil
		}
		out := map[string]any{"projects": projects}
		if totalCount != nil {
			out["totalCount"] = totalCount
		}
		return out
	case "lokalise.list_project_languages":
		languages, ok := object["languages"].([]any)
		if !ok {
			return nil
		}
		out := map[string]any{"projectId": projectID, "languages": languages}
		if totalCount != nil {
			out["totalCount"] = totalCount
		}
		return out
	case "lokalise.list_keys":
		keys, ok := object["keys"].([]any)
		if !ok {
			return nil
		}
		out := map[string]any{"projectId": projectID, "keys": keys}
		if totalCount != nil {
			out["totalCount"] = totalCount
		}
		return out
	case "lokalise.list_translations":
		translations, ok := object["translations"].([]any)
		if !ok {
			return nil
		}
		out := map[string]any{"projectId": projectID, "translations": translations}
		if totalCount != nil {
			out["totalCount"] = totalCount
		}
		return out
	case "lokalise.create_keys":
		keys, ok := object["keys"].([]any)
		if !ok {
			return nil
		}
		return map[string]any{"projectId": projectID, "keys": keys}
	case "lokalise.delete_key":
		keysLocked, _, _ := providers.ProviderOptionalInt(object, "keys_locked")
		return map[string]any{"projectId": projectID, "keyRemoved": object["key_removed"] == true, "keysLocked": keysLocked}
	case "lokalise.get_project":
		return map[string]any{"project": object}
	case "lokalise.get_key", "lokalise.update_key":
		key, ok := object["key"].(map[string]any)
		if !ok {
			return nil
		}
		return map[string]any{"projectId": projectID, "key": key}
	case "lokalise.get_translation", "lokalise.update_translation":
		translation, ok := object["translation"].(map[string]any)
		if !ok {
			return nil
		}
		return map[string]any{"projectId": projectID, "translation": translation}
	}

	return nil
}

func lokaliseErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Lokalise")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error_description", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
		if nested, ok := object[key].(map[string]any); ok {
			if text := providers.ProviderStringOrEmpty(nested["message"]); text != "" {
				return text
			}
		}
	}

	return http.StatusText(status)
}
