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

const jotformDefaultBaseURL = "https://api.jotform.com"

// JotformExecutor implements the Jotform API actions.
type JotformExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJotformExecutor() *JotformExecutor {
	return &JotformExecutor{Client: http.DefaultClient, BaseURL: jotformDefaultBaseURL}
}

func (e *JotformExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return jotformDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JotformExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Jotform", providers.APIKeyHeader("APIKEY", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "jotform.")
	var method, path string
	var query url.Values
	var form url.Values
	switch action {
	case "get_current_user":
		path = "/user"
	case "list_forms":
		path = "/user/forms"
		query, err = jotformListQuery(req.Input)
	case "get_form", "list_form_questions", "list_form_submissions", "create_submission":
		formID, idErr := providers.ProviderInputString(req.Input, "formId")
		if idErr != nil {
			return nil, idErr
		}
		switch action {
		case "get_form":
			path = "/form/" + url.PathEscape(formID)
		case "list_form_questions":
			path = "/form/" + url.PathEscape(formID) + "/questions"
		case "list_form_submissions":
			path = "/form/" + url.PathEscape(formID) + "/submissions"
			query, err = jotformListQuery(req.Input)
		case "create_submission":
			path = "/form/" + url.PathEscape(formID) + "/submissions"
			method = http.MethodPost
			form, err = jotformSubmissionForm(req.Input)
		}
	case "get_submission":
		submissionID, idErr := providers.ProviderInputString(req.Input, "submissionId")
		if idErr != nil {
			return nil, idErr
		}
		path = "/submission/" + url.PathEscape(submissionID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}
	if method == "" {
		method = http.MethodGet
	}
	target := e.baseURL() + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"APIKEY": auth.HeaderValue},
	}
	if form != nil {
		call.Form = form
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	envelope, err := providers.ProviderJSONObject(raw, "Jotform")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	responseCode, _, _ := providers.ProviderOptionalInt(envelope, "responseCode")
	if status < 200 || status >= 300 || responseCode >= 400 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, jotformErrorMessage(envelope)), apiKey)
	}
	content := envelope["content"]
	switch action {
	case "get_current_user":
		record, ok := content.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jotform user response is not an object.")
		}
		if _, ok := record["username"].(string); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Jotform user payload.")
		}
		return map[string]any{"user": record}, nil
	case "list_forms":
		items, ok := content.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jotform forms response is not an array.")
		}
		out := map[string]any{"forms": items}
		if resultSet, ok := envelope["resultSet"]; ok {
			out["resultSet"] = resultSet
		}
		return out, nil
	case "get_form":
		record, ok := jotformSingleContent(content)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Jotform form payload.")
		}
		return map[string]any{"form": record}, nil
	case "list_form_questions":
		record, ok := content.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jotform questions response is not an object.")
		}
		return map[string]any{"questions": record}, nil
	case "list_form_submissions":
		items, ok := content.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jotform submissions response is not an array.")
		}
		return map[string]any{"submissions": items}, nil
	case "get_submission":
		record, ok := content.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jotform submission response is not an object.")
		}
		return map[string]any{"submission": record}, nil
	case "create_submission":
		record, ok := content.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Jotform create submission response.")
		}
		submissionID := jotformFirstString(record, "submissionID", "submissionId", "id")
		submissionURL := jotformFirstString(record, "URL", "url")
		if submissionID == "" || submissionURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Jotform create submission response.")
		}
		return map[string]any{"submissionId": submissionID, "submissionUrl": submissionURL}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func jotformSingleContent(content any) (map[string]any, bool) {
	switch typed := content.(type) {
	case map[string]any:
		return typed, true
	case []any:
		if len(typed) == 1 {
			record, ok := typed[0].(map[string]any)
			return record, ok
		}
	}
	return nil, false
}

func jotformListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, key := range []string{"search", "folder", "orderby"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	if value := providers.ProviderOptionalString(input, "sorting"); value != "" {
		if value != "ASC" && value != "DESC" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sorting must be ASC or DESC.")
		}
		query.Set("sorting", value)
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return nil, err
	} else if ok {
		if offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be a non-negative integer.")
		}
		query.Set("offset", strconv.Itoa(offset))
	}
	return query, nil
}

func jotformSubmissionForm(input map[string]any) (url.Values, error) {
	answers, ok := input["answers"].(map[string]any)
	if !ok || len(answers) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "answers must be a non-empty object.")
	}
	form := url.Values{}
	for key, value := range answers {
		if strings.ContainsAny(key, "[]") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "answer keys contain invalid characters.")
		}
		form.Set("submission["+key+"]", providers.ProviderStringValue(value))
	}
	if flag, ok := input["markAsNew"].(bool); ok {
		if flag {
			form.Set("submission[new]", "1")
		} else {
			form.Set("submission[new]", "0")
		}
	}
	if flag, ok := input["flag"].(bool); ok {
		if flag {
			form.Set("submission[flag]", "1")
		} else {
			form.Set("submission[flag]", "0")
		}
	}
	return form, nil
}

func jotformErrorMessage(envelope map[string]any) string {
	if text, ok := envelope["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if content, ok := envelope["content"].(map[string]any); ok {
		if text, ok := content["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func jotformFirstString(record map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}
