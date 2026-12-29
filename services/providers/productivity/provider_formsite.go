package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const formsiteDefaultBaseURL = "https://fs8.formsite.com/api/v2"

type formsiteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFormsiteExecutor() *formsiteExecutor {
	return &formsiteExecutor{client: http.DefaultClient, baseURL: formsiteDefaultBaseURL}
}

type formsiteCredential struct {
	apiKey  string
	baseURL string
	userDir string
}

func (e *formsiteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var cred struct {
		APIKey     string `json:"apiKey"`
		APIBaseURL string `json:"apiBaseUrl"`
		UserDir    string `json:"userDir"`
	}
	key, err := providers.ParseAPIKeyCredential(req.Credentials, "Formsite")
	if err != nil {
		return nil, err
	}
	cred.APIKey = ""
	cred.APIBaseURL = ""
	cred.UserDir = ""
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Formsite Connection credential must be JSON with an apiKey.")
	}
	baseURL, err := formsiteBaseURL(cred.APIBaseURL)
	if err != nil {
		return nil, err
	}
	if e.baseURL != formsiteDefaultBaseURL {
		baseURL = e.baseURL
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	userDir := providers.ProviderOptionalString(input, "user_dir")
	if userDir == "" {
		userDir = strings.TrimSpace(cred.UserDir)
	}
	credential := formsiteCredential{apiKey: key, baseURL: baseURL, userDir: userDir}

	method := http.MethodGet
	path := ""
	var form url.Values
	notFoundAsInvalidInput := false
	switch req.ActionID {
	case "formsite.list_forms":
		if userDir == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "user_dir is required.")
		}
		path = "/" + providers.JSEncode(userDir) + "/forms"
	case "formsite.get_form":
		formDir, err := providers.ProviderInputString(input, "form_dir")
		if err != nil {
			return nil, err
		}
		path = "/" + providers.JSEncode(userDir) + "/forms/" + providers.JSEncode(formDir)
		notFoundAsInvalidInput = true
	case "formsite.get_form_items":
		formDir, err := providers.ProviderInputString(input, "form_dir")
		if err != nil {
			return nil, err
		}
		path = "/" + providers.JSEncode(userDir) + "/forms/" + providers.JSEncode(formDir) + "/items"
		if label := providers.ProviderOptionalString(input, "results_labels"); label != "" {
			form = url.Values{"results_labels": {label}}
		}
		notFoundAsInvalidInput = true
	case "formsite.get_form_results":
		formDir := providers.ProviderOptionalString(input, "form_id")
		if formDir == "" {
			formDir = providers.ProviderOptionalString(input, "form_dir")
		}
		if formDir == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "form_id is required.")
		}
		path = "/" + providers.JSEncode(userDir) + "/forms/" + providers.JSEncode(formDir) + "/results"
		form = formsiteResultsQuery(input)
		notFoundAsInvalidInput = true
	case "formsite.list_webhooks":
		formDir, err := providers.ProviderInputString(input, "form_dir")
		if err != nil {
			return nil, err
		}
		path = "/" + providers.JSEncode(userDir) + "/forms/" + providers.JSEncode(formDir) + "/webhooks"
		notFoundAsInvalidInput = true
	case "formsite.upsert_webhook":
		formDir, err := providers.ProviderInputString(input, "form_dir")
		if err != nil {
			return nil, err
		}
		event, err := providers.ProviderInputString(input, "event")
		if err != nil {
			return nil, err
		}
		hookURL, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		path = "/" + providers.JSEncode(userDir) + "/forms/" + providers.JSEncode(formDir) + "/webhooks"
		form = url.Values{"event": {event}, "url": {hookURL}}
		if handshake := providers.ProviderOptionalString(input, "handshake_key"); handshake != "" {
			form.Set("handshake_key", handshake)
		}
		method = http.MethodPost
		notFoundAsInvalidInput = true
	case "formsite.delete_webhook":
		formDir, err := providers.ProviderInputString(input, "form_dir")
		if err != nil {
			return nil, err
		}
		hookURL, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		path = "/" + providers.JSEncode(userDir) + "/forms/" + providers.JSEncode(formDir) + "/webhooks"
		form = url.Values{"url": {hookURL}}
		method = http.MethodDelete
		notFoundAsInvalidInput = true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if userDir == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "user_dir is required.")
	}

	target := strings.TrimRight(credential.baseURL, "/") + path
	if method == http.MethodGet && len(form) > 0 {
		target += "?" + form.Encode()
	}
	headers := map[string]string{"authorization": "bearer " + credential.apiKey}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if method != http.MethodGet {
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
		call.Form = form
	}
	raw, status, callErr := providers.DoProviderCall(ctx, e.client, call)
	if callErr != nil {
		return nil, providers.ProviderRedactError(callErr, credential.apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := formsiteErrorMessage(payload, status)
		if notFoundAsInvalidInput && status == http.StatusNotFound {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), credential.apiKey)
		}
		return nil, providers.ProviderRedactError(formsiteStatusError(status, message), credential.apiKey)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Formsite returned invalid JSON."), credential.apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Formsite response must be an object.")
	}
	switch req.ActionID {
	case "formsite.delete_webhook":
		return map[string]any{"deleted": true}, nil
	case "formsite.get_form":
		forms, _ := record["forms"].([]any)
		if len(forms) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Formsite returned no form for get_form.")
		}
		return map[string]any{"form": forms[0]}, nil
	default:
		return record, nil
	}
}

func formsiteBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" ||
		!strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/api/v2") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Formsite requires an HTTPS apiBaseUrl ending in /api/v2.")
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return parsed.String(), nil
}

func formsiteResultsQuery(input map[string]any) url.Values {
	query := url.Values{}
	for _, key := range []string{"after_date", "before_date", "after_id", "before_id", "sort_id",
		"results_view", "sort_direction", "search_method", "results_labels"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	for _, key := range []string{"limit", "page"} {
		if value := providers.ProviderStringValue(input[key]); value != "" {
			query.Set(key, value)
		}
	}
	for _, operator := range []string{"search_equals", "search_contains", "search_begins", "search_ends"} {
		if clauses, ok := input[operator].(map[string]any); ok {
			for field, value := range clauses {
				query.Set(fmt.Sprintf("%s[%s]", operator, field), providers.ProviderStringValue(value))
			}
		}
	}
	return query
}

func formsiteErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("Formsite request failed with HTTP %d", status)
	}
	for _, key := range []string{"message", "error", "error_message"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	return fmt.Sprintf("Formsite request failed with HTTP %d", status)
}

func formsiteStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
