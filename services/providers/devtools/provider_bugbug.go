package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bugbugBaseURL = "https://app.bugbug.io"

type bugbugExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBugbugExecutor() *bugbugExecutor {
	return &bugbugExecutor{client: http.DefaultClient, baseURL: bugbugBaseURL}
}

func (e *bugbugExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bugbug.list_tests", "bugbug.get_test", "bugbug.list_suites", "bugbug.get_suite",
		"bugbug.list_profiles", "bugbug.list_test_runs", "bugbug.run_test", "bugbug.get_test_run_status":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "BugBug", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "bugbug.list_tests", "bugbug.list_suites", "bugbug.list_profiles", "bugbug.list_test_runs":
		path := map[string]string{
			"bugbug.list_tests":     "/api/v2/tests/",
			"bugbug.list_suites":    "/api/v2/suites/",
			"bugbug.list_profiles":  "/api/v2/profiles/",
			"bugbug.list_test_runs": "/api/v2/testruns/",
		}[req.ActionID]
		query, err := bugbugListQuery(req.ActionID, input)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, path, query, nil, false)
	case "bugbug.get_test":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, "/api/v2/tests/"+url.PathEscape(id)+"/", nil, nil, true)
	case "bugbug.get_suite":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, "/api/v2/suites/"+url.PathEscape(id)+"/", nil, nil, true)
	case "bugbug.run_test":
		testID, err := providers.ProviderInputString(input, "testId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"testId": testID}
		if value, present := input["runProfileId"]; present {
			if value == nil {
				body["runProfileId"] = nil
			} else if text := providers.ProviderOptionalString(input, "runProfileId"); text != "" {
				body["runProfileId"] = text
			}
		}
		if value, present := input["variables"]; present && value != nil {
			body["variables"] = value
		}
		return e.request(ctx, auth, http.MethodPost, "/api/v2/testruns/", nil, body, false)
	default:
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, auth, http.MethodGet, "/api/v2/testruns/"+url.PathEscape(id)+"/status/", nil, nil, true)
	}
}

func (e *bugbugExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any, notFoundAsInvalidInput bool) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "user-agent": providers.ProviderUserAgent}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
		headers["content-type"] = "application/json"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := bugbugPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(bugbugError(status, payload, notFoundAsInvalidInput), auth.HeaderValue)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bugbug response body must be an object")
	}

	return record, nil
}

func bugbugListQuery(actionID string, input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"page", "page_size"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
			return nil, err
		} else if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	fields := []string{"query", "ordering"}
	if actionID == "bugbug.list_test_runs" {
		fields = []string{"ordering", "started_after", "started_before", "status", "test_id"}
	}
	for _, name := range fields {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}

	return query, nil
}

func bugbugPayload(raw []byte) any {
	text := string(raw)
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func bugbugError(status int, payload any, notFoundAsInvalidInput bool) error {
	message := bugbugErrorMessage(payload)
	if message == "" {
		message = "bugbug request failed with " + strconv.Itoa(status)
	}

	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status == http.StatusNotFound && notFoundAsInvalidInput:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 500:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func bugbugErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"detail", "message", "error"} {
		if value, ok := record[name].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return ""
}
