package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bugsnagBaseURL = "https://api.bugsnag.com"

var bugsnagNextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

type bugsnagExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBugsnagExecutor() *bugsnagExecutor {
	return &bugsnagExecutor{client: http.DefaultClient, baseURL: bugsnagBaseURL}
}

func (e *bugsnagExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bugsnag.list_organizations", "bugsnag.get_organization", "bugsnag.list_organization_projects",
		"bugsnag.list_project_errors", "bugsnag.list_error_events", "bugsnag.get_latest_error_event",
		"bugsnag.list_project_releases":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Bugsnag", providers.APIKeyHeader("Authorization", "token "))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "bugsnag.list_organizations":
		query := url.Values{}
		if value, ok := input["admin"].(bool); ok {
			query.Set("admin", strconv.FormatBool(value))
		}
		bugsnagSetNumber(query, "per_page", input, "perPage")
		payload, header, err := e.request(ctx, auth, "/user/organizations", query, false)
		if err != nil {
			return nil, err
		}
		items, err := bugsnagArray(payload, "bugsnag organizations")
		if err != nil {
			return nil, err
		}
		return map[string]any{"organizations": items, "pagination": bugsnagPagination(header)}, nil
	case "bugsnag.get_organization":
		organizationID, err := providers.ProviderInputString(input, "organizationId")
		if err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, auth, "/organizations/"+url.PathEscape(organizationID), nil, true)
		if err != nil {
			return nil, err
		}
		organization, err := bugsnagObject(payload, "bugsnag organization")
		if err != nil {
			return nil, err
		}
		return map[string]any{"organization": organization}, nil
	case "bugsnag.list_organization_projects":
		organizationID, err := providers.ProviderInputString(input, "organizationId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for inputName, queryName := range map[string]string{"query": "q", "sort": "sort", "direction": "direction"} {
			if value := providers.ProviderOptionalString(input, inputName); value != "" {
				query.Set(queryName, value)
			}
		}
		bugsnagSetNumber(query, "per_page", input, "perPage")
		payload, header, err := e.request(ctx, auth, "/organizations/"+url.PathEscape(organizationID)+"/projects", query, true)
		if err != nil {
			return nil, err
		}
		items, err := bugsnagArray(payload, "bugsnag projects")
		if err != nil {
			return nil, err
		}
		return map[string]any{"projects": items, "pagination": bugsnagPagination(header)}, nil
	case "bugsnag.list_project_errors":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, name := range []string{"base", "sort", "direction"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(name, value)
			}
		}
		bugsnagSetNumber(query, "per_page", input, "perPage")
		payload, header, err := e.request(ctx, auth, "/projects/"+url.PathEscape(projectID)+"/errors", query, true)
		if err != nil {
			return nil, err
		}
		items, err := bugsnagArray(payload, "bugsnag errors")
		if err != nil {
			return nil, err
		}
		return map[string]any{"errors": items, "pagination": bugsnagPagination(header)}, nil
	case "bugsnag.list_error_events":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		errorID, err := providers.ProviderInputString(input, "errorId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, name := range []string{"base", "direction"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(name, value)
			}
		}
		bugsnagSetNumber(query, "per_page", input, "perPage")
		payload, header, err := e.request(ctx, auth, "/projects/"+url.PathEscape(projectID)+"/errors/"+url.PathEscape(errorID)+"/events", query, true)
		if err != nil {
			return nil, err
		}
		items, err := bugsnagArray(payload, "bugsnag error events")
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": items, "pagination": bugsnagPagination(header)}, nil
	case "bugsnag.get_latest_error_event":
		errorID, err := providers.ProviderInputString(input, "errorId")
		if err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, auth, "/errors/"+url.PathEscape(errorID)+"/latest_event", nil, true)
		if err != nil {
			return nil, err
		}
		event, err := bugsnagObject(payload, "bugsnag latest event")
		if err != nil {
			return nil, err
		}
		return map[string]any{"event": event}, nil
	default:
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, name := range []string{"releaseStage", "base", "sort"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				queryName := name
				if name == "releaseStage" {
					queryName = "release_stage"
				}
				query.Set(queryName, value)
			}
		}
		bugsnagSetNumber(query, "offset", input, "offset")
		bugsnagSetNumber(query, "per_page", input, "perPage")
		payload, header, err := e.request(ctx, auth, "/projects/"+url.PathEscape(projectID)+"/releases", query, true)
		if err != nil {
			return nil, err
		}
		items, err := bugsnagArray(payload, "bugsnag releases")
		if err != nil {
			return nil, err
		}
		return map[string]any{"releases": items, "pagination": bugsnagPagination(header)}, nil
	}
}

func (e *bugsnagExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values, notFoundAsInvalidInput bool) (any, http.Header, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
			"user-agent":    providers.ProviderUserAgent,
		},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := bugsnagPayload(raw)
	if status < 200 || status >= 300 {
		return nil, nil, providers.ProviderRedactError(bugsnagError(status, payload, notFoundAsInvalidInput), auth.HeaderValue)
	}

	return payload, header, nil
}

func bugsnagSetNumber(query url.Values, queryName string, input map[string]any, name string) {
	if value, ok, err := providers.ProviderOptionalNumber(input, name); err == nil && ok {
		query.Set(queryName, strconv.FormatFloat(value, 'f', -1, 64))
	}
}

func bugsnagPayload(raw []byte) any {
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

func bugsnagError(status int, payload any, notFoundAsInvalidInput bool) error {
	message := bugsnagErrorMessage(payload)
	if message == "" {
		message = "Bugsnag request failed with " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusForbidden, message)
	case status == http.StatusNotFound && notFoundAsInvalidInput:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func bugsnagErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"error", "message"} {
		if value, ok := record[name].(string); ok && value != "" {
			return value
		}
	}
	if items, ok := record["errors"].([]any); ok && len(items) > 0 {
		if text, ok := items[0].(string); ok {
			return text
		}
	}

	return ""
}

func bugsnagArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s payload is invalid", label)
	}

	return items, nil
}

func bugsnagObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s payload is invalid", label)
	}

	return record, nil
}

func bugsnagPagination(header http.Header) map[string]any {
	totalCount := any(nil)
	if text := header.Get("X-Total-Count"); text != "" {
		if number, err := strconv.Atoi(text); err == nil {
			totalCount = number
		}
	}
	var nextURL any
	if match := bugsnagNextLink.FindStringSubmatch(header.Get("Link")); len(match) == 2 {
		nextURL = match[1]
	}

	return map[string]any{"nextUrl": nextURL, "totalCount": totalCount}
}
