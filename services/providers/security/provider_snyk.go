package security

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const snykAPIBaseURL = "https://api.snyk.io/rest"

type snykExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSnykExecutor() *snykExecutor {
	return &snykExecutor{client: http.DefaultClient, baseURL: snykAPIBaseURL}
}

var snykCommaArrays = map[string]bool{
	"ids": true, "names": true, "names_start_with": true, "origins": true, "types": true,
	"expand": true, "tags": true, "business_criticality": true, "environment": true,
	"lifecycle": true, "effective_severity_level": true, "status": true,
}

func (e *snykExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Snyk", providers.APIKeyHeader("authorization", "token "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "snyk.")
	query := url.Values{}
	query.Set("version", "2024-10-15")
	var path, key string

	switch action {
	case "get_self":
		path = "/self"
	case "list_orgs":
		path, key = "/orgs", "organizations"
		if err := snykSetCursor(query, input); err != nil {
			return nil, err
		}
		snykSetQuery(query, input, map[string]string{
			"groupId": "group_id", "slug": "slug", "name": "name", "isPersonal": "is_personal",
		})
		if flag, ok := input["includeMemberRole"].(bool); ok && flag {
			query.Set("expand", "member_role")
		}
	case "get_org":
		orgID, err := providers.ProviderInputString(input, "orgId")
		if err != nil {
			return nil, err
		}
		path = "/orgs/" + providers.JSEncode(strings.TrimSpace(orgID))
	case "list_projects":
		orgID, err := providers.ProviderInputString(input, "orgId")
		if err != nil {
			return nil, err
		}
		path, key = "/orgs/"+providers.JSEncode(strings.TrimSpace(orgID))+"/projects", "projects"
		if err := snykSetCursor(query, input); err != nil {
			return nil, err
		}
		snykSetQuery(query, input, map[string]string{
			"targetReference": "target_reference", "targetFile": "target_file", "targetRuntime": "target_runtime",
			"cliMonitoredBefore": "cli_monitored_before", "cliMonitoredAfter": "cli_monitored_after",
			"includeLatestIssueCounts": "meta.latest_issue_counts", "includeLatestDependencyTotal": "meta.latest_dependency_total",
		})
		snykSetArrayQuery(query, input, map[string]string{
			"targetIds": "target_id", "projectIds": "ids", "names": "names", "namesStartWith": "names_start_with",
			"origins": "origins", "types": "types", "tags": "tags", "businessCriticality": "business_criticality",
			"environment": "environment", "lifecycle": "lifecycle",
		})
		if flag, ok := input["includeTarget"].(bool); ok && flag {
			query.Set("expand", "target")
		}
	case "get_project":
		orgID, err := providers.ProviderInputString(input, "orgId")
		if err != nil {
			return nil, err
		}
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/orgs/" + providers.JSEncode(strings.TrimSpace(orgID)) + "/projects/" + providers.JSEncode(strings.TrimSpace(projectID))
		if flag, ok := input["includeTarget"].(bool); ok && flag {
			query.Set("expand", "target")
		}
		snykSetQuery(query, input, map[string]string{
			"includeLatestIssueCounts": "meta.latest_issue_counts", "includeLatestDependencyTotal": "meta.latest_dependency_total",
		})
	case "list_org_issues":
		orgID, err := providers.ProviderInputString(input, "orgId")
		if err != nil {
			return nil, err
		}
		path, key = "/orgs/"+providers.JSEncode(strings.TrimSpace(orgID))+"/issues", "issues"
		if err := snykSetCursor(query, input); err != nil {
			return nil, err
		}
		snykSetQuery(query, input, map[string]string{
			"scanItemId": "scan_item.id", "scanItemType": "scan_item.type", "type": "type",
			"updatedBefore": "updated_before", "updatedAfter": "updated_after",
			"createdBefore": "created_before", "createdAfter": "created_after", "ignored": "ignored",
		})
		snykSetArrayQuery(query, input, map[string]string{
			"effectiveSeverityLevel": "effective_severity_level", "status": "status",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/vnd.api+json", "authorization": "token " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := snykErrorMessage(record)
		if message == "" {
			message = "Snyk request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Snyk returned a non-object response")
	}

	switch action {
	case "get_self":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Snyk principal response was missing data")
		}
		return map[string]any{"principal": data, "raw": record}, nil
	case "get_org":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Snyk organization response was missing data")
		}
		return map[string]any{"orgId": strings.TrimSpace(input["orgId"].(string)), "organization": data, "raw": record}, nil
	case "get_project":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Snyk project response was missing data")
		}
		return map[string]any{
			"orgId":     strings.TrimSpace(input["orgId"].(string)),
			"projectId": strings.TrimSpace(input["projectId"].(string)),
			"project":   data,
			"raw":       record,
		}, nil
	default:
		data, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Snyk %s response data must be an array", key)
		}
		links, _ := record["links"].(map[string]any)
		if links == nil {
			links = map[string]any{}
		}
		out := map[string]any{key: data, "links": links, "meta": record["meta"], "raw": record}
		if action == "list_projects" || action == "list_org_issues" {
			out["orgId"] = strings.TrimSpace(input["orgId"].(string))
		}
		return out, nil
	}
}

func snykErrorMessage(record map[string]any) string {
	for _, key := range []string{"detail", "title", "message"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			for _, key := range []string{"detail", "title", "message"} {
				if text, ok := entry[key].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return ""
}

func snykSetCursor(query url.Values, input map[string]any) error {
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if value%10 != 0 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be a multiple of 10")
		}
		query.Set("limit", strconv.Itoa(value))
	}
	snykSetQuery(query, input, map[string]string{"startingAfter": "starting_after", "endingBefore": "ending_before"})
	return nil
}

func snykSetQuery(query url.Values, input map[string]any, names map[string]string) {
	for inputKey, upstream := range names {
		switch typed := input[inputKey].(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				query.Set(upstream, trimmed)
			}
		case bool:
			query.Set(upstream, strconv.FormatBool(typed))
		case int, float64:
			query.Set(upstream, providers.ProviderStringValue(typed))
		}
	}
}

func snykSetArrayQuery(query url.Values, input map[string]any, names map[string]string) {
	for inputKey, upstream := range names {
		items, ok, err := providers.ProviderStringList(input, inputKey)
		if err != nil || !ok {
			continue
		}
		trimmed := make([]string, 0, len(items))
		for _, item := range items {
			if value := strings.TrimSpace(item); value != "" {
				trimmed = append(trimmed, value)
			}
		}
		if len(trimmed) > 0 {
			if snykCommaArrays[upstream] {
				query.Set(upstream, strings.Join(trimmed, ","))
			} else {
				for _, item := range trimmed {
					query.Add(upstream, item)
				}
			}
		}
	}
}
