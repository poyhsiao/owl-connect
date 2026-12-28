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

const salesforceAPIBaseURL = "https://login.salesforce.com/services/data/v66.0"

type SalesforceRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var salesforceRequiredFields = map[string][]string{
	"salesforce.cancel_bulk_job":             []string{"handle"},
	"salesforce.clone_report":                []string{"reportId"},
	"salesforce.convert_leads":               []string{"conversions"},
	"salesforce.create_chatter_comment":      []string{"feedElementId", "body"},
	"salesforce.create_chatter_feed_element": []string{"subjectId"},
	"salesforce.create_record":               []string{"objectName", "fields"},
	"salesforce.create_record_tree":          []string{"objectName", "records"},
	"salesforce.create_records":              []string{"records"},
	"salesforce.create_report":               []string{"reportMetadata"},
	"salesforce.delete_file":                 []string{"fileId"},
	"salesforce.delete_record":               []string{"objectName", "recordId"},
	"salesforce.delete_records":              []string{"recordIds"},
	"salesforce.describe_invocable_action":   []string{"category", "actionName"},
	"salesforce.describe_list_view":          []string{"objectName", "listViewId"},
	"salesforce.describe_object":             []string{"objectName"},
	"salesforce.describe_report":             []string{"reportId"},
	"salesforce.download_file":               []string{"fileId"},
	"salesforce.execute_composite":           []string{"requests"},
	"salesforce.execute_composite_graph":     []string{"graphs"},
	"salesforce.execute_quick_action":        []string{"actionName", "fields"},
	"salesforce.get_apex_log":                []string{"logId"},
	"salesforce.get_bulk_ingest_result":      []string{"handle"},
	"salesforce.get_bulk_query_result":       []string{"handle"},
	"salesforce.get_chatter_feed_element":    []string{"feedElementId"},
	"salesforce.get_current_user":            nil,
	"salesforce.get_dashboard":               []string{"dashboardId"},
	"salesforce.get_dashboard_status":        []string{"dashboardId"},
	"salesforce.get_email_template":          []string{"templateId"},
	"salesforce.get_file":                    []string{"fileId"},
	"salesforce.get_knowledge_article":       []string{"language"},
	"salesforce.get_list_view_records":       []string{"objectName", "listViewId"},
	"salesforce.get_lookup_suggestions":      []string{"objectName", "fieldName", "sourceFields"},
	"salesforce.get_org_limits":              nil,
	"salesforce.get_picklist_values":         []string{"objectName", "recordTypeId"},
	"salesforce.get_quick_action_defaults":   []string{"objectName", "actionName"},
	"salesforce.get_record":                  []string{"objectName", "recordId"},
	"salesforce.get_record_by_external_id":   []string{"objectName", "externalIdField", "externalId"},
	"salesforce.get_record_counts":           nil,
	"salesforce.get_record_create_defaults":  []string{"objectName"},
	"salesforce.get_record_layout":           []string{"objectName"},
	"salesforce.get_records":                 []string{"objectName", "recordIds", "fields"},
	"salesforce.get_related_records":         []string{"objectName", "recordId", "relationships"},
	"salesforce.get_report_result":           []string{"handle"},
	"salesforce.get_tooling_record":          []string{"objectName", "recordId"},
	"salesforce.invoke_action":               []string{"category", "actionName", "inputs"},
	"salesforce.link_file":                   []string{"fileId", "recordId"},
	"salesforce.list_approval_processes":     nil,
	"salesforce.list_chatter_comments":       []string{"feedElementId"},
	"salesforce.list_chatter_feed_elements":  []string{"feedType"},
	"salesforce.list_dashboards":             nil,
	"salesforce.list_deleted_records":        []string{"objectName", "start", "end"},
	"salesforce.list_email_templates":        nil,
	"salesforce.list_file_shares":            []string{"fileId"},
	"salesforce.list_invocable_actions":      []string{"category"},
	"salesforce.list_knowledge_articles":     []string{"language"},
	"salesforce.list_list_views":             []string{"objectName"},
	"salesforce.list_objects":                nil,
	"salesforce.list_pending_approvals":      []string{"scope"},
	"salesforce.list_quick_actions":          nil,
	"salesforce.list_record_files":           []string{"recordId"},
	"salesforce.list_reports":                nil,
	"salesforce.list_updated_records":        []string{"objectName", "start", "end"},
	"salesforce.parameterized_search":        []string{"request"},
	"salesforce.query":                       []string{"soql"},
	"salesforce.query_more":                  []string{"nextRecordsUrl"},
	"salesforce.refresh_dashboard":           []string{"dashboardId"},
	"salesforce.review_approval_requests":    []string{"requests"},
	"salesforce.run_report":                  []string{"reportId"},
	"salesforce.save_report":                 []string{"reportId", "reportMetadata"},
	"salesforce.search_records":              []string{"sosl"},
	"salesforce.send_email":                  []string{"email"},
	"salesforce.send_email_from_template":    []string{"email"},
	"salesforce.submit_bulk_ingest":          []string{"objectName", "operation", "csvUrl"},
	"salesforce.submit_bulk_query":           []string{"soql"},
	"salesforce.submit_for_approval":         []string{"requests"},
	"salesforce.submit_report":               []string{"reportId"},
	"salesforce.tooling_query":               []string{"soql"},
	"salesforce.tooling_query_more":          []string{"nextRecordsUrl"},
	"salesforce.unlink_file":                 []string{"linkId"},
	"salesforce.update_record":               []string{"objectName", "recordId", "fields"},
	"salesforce.update_records":              []string{"records"},
	"salesforce.upload_file":                 []string{"fileUrl", "filename"},
	"salesforce.upsert_record":               []string{"objectName", "externalIdField", "externalId", "fields"},
	"salesforce.upsert_records":              []string{"objectName", "externalIdField", "records"},
}

var salesforceRoutes = map[string]SalesforceRoute{
	"salesforce.cancel_bulk_job": {
		Method: "POST",
		Path:   "/cancel-bulk-job",
		Body:   []string{"handle", "apiVersion"},
	},
	"salesforce.clone_report": {
		Method: "POST",
		Path:   "/clone-report",
		Body:   []string{"reportId", "apiVersion", "reportMetadata"},
	},
	"salesforce.convert_leads": {
		Method: "POST",
		Path:   "/convert-leads",
		Body:   []string{"conversions", "apiVersion"},
	},
	"salesforce.create_chatter_comment": {
		Method: "POST",
		Path:   "/create-chatter-comment",
		Body:   []string{"feedElementId", "body", "apiVersion", "communityId", "capabilities", "threadParentId"},
	},
	"salesforce.create_chatter_feed_element": {
		Method: "POST",
		Path:   "/create-chatter-feed-element",
		Body:   []string{"subjectId", "apiVersion", "communityId", "body", "capabilities", "visibility"},
	},
	"salesforce.create_record": {
		Method: "POST",
		Path:   "/create-record",
		Body:   []string{"objectName", "fields", "apiVersion", "assignmentRule", "duplicateRule"},
	},
	"salesforce.create_record_tree": {
		Method: "POST",
		Path:   "/create-record-tree",
		Body:   []string{"objectName", "records", "apiVersion"},
	},
	"salesforce.create_records": {
		Method: "POST",
		Path:   "/create-records",
		Body:   []string{"records", "apiVersion", "allOrNone"},
	},
	"salesforce.create_report": {
		Method: "POST",
		Path:   "/create-report",
		Body:   []string{"reportMetadata", "apiVersion"},
	},
	"salesforce.delete_file": {
		Method: "DELETE",
		Path:   "/delete-file",
		Body:   []string{"fileId", "apiVersion"},
	},
	"salesforce.delete_record": {
		Method: "DELETE",
		Path:   "/delete-record",
		Body:   []string{"objectName", "recordId", "apiVersion"},
	},
	"salesforce.delete_records": {
		Method: "DELETE",
		Path:   "/delete-records",
		Body:   []string{"recordIds", "apiVersion", "allOrNone"},
	},
	"salesforce.describe_invocable_action": {
		Method: "GET",
		Path:   "/describe-invocable-action",
		Query:  []string{"category", "actionName"},
	},
	"salesforce.describe_list_view": {
		Method: "GET",
		Path:   "/describe-list-view",
		Query:  []string{"objectName", "listViewId"},
	},
	"salesforce.describe_object": {
		Method: "GET",
		Path:   "/describe-object",
		Query:  []string{"objectName"},
	},
	"salesforce.describe_report": {
		Method: "GET",
		Path:   "/describe-report",
		Query:  []string{"reportId"},
	},
	"salesforce.download_file": {
		Method: "GET",
		Path:   "/download-file",
		Query:  []string{"fileId"},
	},
	"salesforce.execute_composite": {
		Method: "POST",
		Path:   "/execute-composite",
		Body:   []string{"requests", "apiVersion", "allOrNone", "collateSubrequests"},
	},
	"salesforce.execute_composite_graph": {
		Method: "POST",
		Path:   "/execute-composite-graph",
		Body:   []string{"graphs", "apiVersion"},
	},
	"salesforce.execute_quick_action": {
		Method: "POST",
		Path:   "/execute-quick-action",
		Body:   []string{"actionName", "fields", "apiVersion", "objectName", "contextId"},
	},
	"salesforce.get_apex_log": {
		Method: "GET",
		Path:   "/get-apex-log",
		Query:  []string{"logId"},
	},
	"salesforce.get_bulk_ingest_result": {
		Method: "GET",
		Path:   "/get-bulk-ingest-result",
		Query:  []string{"handle"},
	},
	"salesforce.get_bulk_query_result": {
		Method: "GET",
		Path:   "/get-bulk-query-result",
		Query:  []string{"handle"},
	},
	"salesforce.get_chatter_feed_element": {
		Method: "GET",
		Path:   "/get-chatter-feed-element",
		Query:  []string{"feedElementId"},
	},
	"salesforce.get_current_user": {
		Method: "GET",
		Path:   "/get-current-user",
	},
	"salesforce.get_dashboard": {
		Method: "GET",
		Path:   "/get-dashboard",
		Query:  []string{"dashboardId"},
	},
	"salesforce.get_dashboard_status": {
		Method: "GET",
		Path:   "/get-dashboard-status",
		Query:  []string{"dashboardId"},
	},
	"salesforce.get_email_template": {
		Method: "GET",
		Path:   "/get-email-template",
		Query:  []string{"templateId"},
	},
	"salesforce.get_file": {
		Method: "GET",
		Path:   "/get-file",
		Query:  []string{"fileId"},
	},
	"salesforce.get_knowledge_article": {
		Method: "GET",
		Path:   "/get-knowledge-article",
		Query:  []string{"language"},
	},
	"salesforce.get_list_view_records": {
		Method: "GET",
		Path:   "/get-list-view-records",
		Query:  []string{"objectName", "listViewId", "limit", "offset"},
	},
	"salesforce.get_lookup_suggestions": {
		Method: "GET",
		Path:   "/get-lookup-suggestions",
		Query:  []string{"objectName", "fieldName", "sourceFields", "page", "pageSize"},
	},
	"salesforce.get_org_limits": {
		Method: "GET",
		Path:   "/get-org-limits",
	},
	"salesforce.get_picklist_values": {
		Method: "GET",
		Path:   "/get-picklist-values",
		Query:  []string{"objectName", "recordTypeId"},
	},
	"salesforce.get_quick_action_defaults": {
		Method: "GET",
		Path:   "/get-quick-action-defaults",
		Query:  []string{"objectName", "actionName"},
	},
	"salesforce.get_record": {
		Method: "GET",
		Path:   "/get-record",
		Query:  []string{"objectName", "recordId"},
	},
	"salesforce.get_record_by_external_id": {
		Method: "GET",
		Path:   "/get-record-by-external-id",
		Query:  []string{"objectName", "externalIdField", "externalId"},
	},
	"salesforce.get_record_counts": {
		Method: "GET",
		Path:   "/get-record-counts",
	},
	"salesforce.get_record_create_defaults": {
		Method: "GET",
		Path:   "/get-record-create-defaults",
		Query:  []string{"objectName"},
	},
	"salesforce.get_record_layout": {
		Method: "GET",
		Path:   "/get-record-layout",
		Query:  []string{"objectName"},
	},
	"salesforce.get_records": {
		Method: "GET",
		Path:   "/get-records",
		Query:  []string{"objectName", "recordIds", "fields"},
	},
	"salesforce.get_related_records": {
		Method: "GET",
		Path:   "/get-related-records",
		Query:  []string{"objectName", "recordId", "relationships"},
	},
	"salesforce.get_report_result": {
		Method: "GET",
		Path:   "/get-report-result",
		Query:  []string{"handle"},
	},
	"salesforce.get_tooling_record": {
		Method: "GET",
		Path:   "/get-tooling-record",
		Query:  []string{"objectName", "recordId"},
	},
	"salesforce.invoke_action": {
		Method: "POST",
		Path:   "/invoke-action",
		Body:   []string{"category", "actionName", "inputs", "apiVersion", "actionType"},
	},
	"salesforce.link_file": {
		Method: "POST",
		Path:   "/link-file",
		Body:   []string{"fileId", "recordId", "apiVersion", "shareType", "visibility"},
	},
	"salesforce.list_approval_processes": {
		Method: "GET",
		Path:   "/list-approval-processes",
	},
	"salesforce.list_chatter_comments": {
		Method: "GET",
		Path:   "/list-chatter-comments",
		Query:  []string{"feedElementId", "page", "pageSize", "sort"},
	},
	"salesforce.list_chatter_feed_elements": {
		Method: "GET",
		Path:   "/list-chatter-feed-elements",
		Query:  []string{"feedType", "page", "pageSize", "filter", "sort"},
	},
	"salesforce.list_dashboards": {
		Method: "GET",
		Path:   "/list-dashboards",
	},
	"salesforce.list_deleted_records": {
		Method: "GET",
		Path:   "/list-deleted-records",
		Query:  []string{"objectName", "start", "end"},
	},
	"salesforce.list_email_templates": {
		Method: "GET",
		Path:   "/list-email-templates",
		Query:  []string{"limit"},
	},
	"salesforce.list_file_shares": {
		Method: "GET",
		Path:   "/list-file-shares",
		Query:  []string{"fileId"},
	},
	"salesforce.list_invocable_actions": {
		Method: "GET",
		Path:   "/list-invocable-actions",
		Query:  []string{"category"},
	},
	"salesforce.list_knowledge_articles": {
		Method: "GET",
		Path:   "/list-knowledge-articles",
		Query:  []string{"language", "sort", "order", "pageSize"},
	},
	"salesforce.list_list_views": {
		Method: "GET",
		Path:   "/list-list-views",
		Query:  []string{"objectName"},
	},
	"salesforce.list_objects": {
		Method: "GET",
		Path:   "/list-objects",
	},
	"salesforce.list_pending_approvals": {
		Method: "GET",
		Path:   "/list-pending-approvals",
		Query:  []string{"scope"},
	},
	"salesforce.list_quick_actions": {
		Method: "GET",
		Path:   "/list-quick-actions",
	},
	"salesforce.list_record_files": {
		Method: "GET",
		Path:   "/list-record-files",
		Query:  []string{"recordId"},
	},
	"salesforce.list_reports": {
		Method: "GET",
		Path:   "/list-reports",
	},
	"salesforce.list_updated_records": {
		Method: "GET",
		Path:   "/list-updated-records",
		Query:  []string{"objectName", "start", "end"},
	},
	"salesforce.parameterized_search": {
		Method: "GET",
		Path:   "/parameterized-search",
		Query:  []string{"request"},
	},
	"salesforce.query": {
		Method: "GET",
		Path:   "/query",
		Query:  []string{"soql"},
	},
	"salesforce.query_more": {
		Method: "GET",
		Path:   "/query-more",
		Query:  []string{"nextRecordsUrl"},
	},
	"salesforce.refresh_dashboard": {
		Method: "POST",
		Path:   "/refresh-dashboard",
		Body:   []string{"dashboardId", "apiVersion", "runningUser", "filter1", "filter2", "filter3"},
	},
	"salesforce.review_approval_requests": {
		Method: "POST",
		Path:   "/review-approval-requests",
		Body:   []string{"requests", "apiVersion"},
	},
	"salesforce.run_report": {
		Method: "GET",
		Path:   "/run-report",
		Query:  []string{"reportId"},
	},
	"salesforce.save_report": {
		Method: "POST",
		Path:   "/save-report",
		Body:   []string{"reportId", "reportMetadata", "apiVersion"},
	},
	"salesforce.search_records": {
		Method: "GET",
		Path:   "/search-records",
		Query:  []string{"sosl"},
	},
	"salesforce.send_email": {
		Method: "POST",
		Path:   "/send-email",
		Body:   []string{"email", "apiVersion"},
	},
	"salesforce.send_email_from_template": {
		Method: "POST",
		Path:   "/send-email-from-template",
		Body:   []string{"email", "apiVersion"},
	},
	"salesforce.submit_bulk_ingest": {
		Method: "POST",
		Path:   "/submit-bulk-ingest",
		Body:   []string{"objectName", "operation", "csvUrl", "apiVersion", "externalIdField", "assignmentRuleId", "columnDelimiter", "lineEnding"},
	},
	"salesforce.submit_bulk_query": {
		Method: "POST",
		Path:   "/submit-bulk-query",
		Body:   []string{"soql", "apiVersion", "includeDeleted", "columnDelimiter", "lineEnding"},
	},
	"salesforce.submit_for_approval": {
		Method: "POST",
		Path:   "/submit-for-approval",
		Body:   []string{"requests", "apiVersion"},
	},
	"salesforce.submit_report": {
		Method: "POST",
		Path:   "/submit-report",
		Body:   []string{"reportId", "apiVersion", "includeDetails", "metadata"},
	},
	"salesforce.tooling_query": {
		Method: "GET",
		Path:   "/tooling-query",
		Query:  []string{"soql"},
	},
	"salesforce.tooling_query_more": {
		Method: "GET",
		Path:   "/tooling-query-more",
		Query:  []string{"nextRecordsUrl"},
	},
	"salesforce.unlink_file": {
		Method: "POST",
		Path:   "/unlink-file",
		Body:   []string{"linkId", "apiVersion"},
	},
	"salesforce.update_record": {
		Method: "PATCH",
		Path:   "/update-record",
		Body:   []string{"objectName", "recordId", "fields", "apiVersion", "assignmentRule", "duplicateRule"},
	},
	"salesforce.update_records": {
		Method: "PATCH",
		Path:   "/update-records",
		Body:   []string{"records", "apiVersion", "allOrNone"},
	},
	"salesforce.upload_file": {
		Method: "POST",
		Path:   "/upload-file",
		Body:   []string{"fileUrl", "filename", "apiVersion", "metadata"},
	},
	"salesforce.upsert_record": {
		Method: "POST",
		Path:   "/upsert-record",
		Body:   []string{"objectName", "externalIdField", "externalId", "fields", "apiVersion", "assignmentRule", "duplicateRule", "updateOnly"},
	},
	"salesforce.upsert_records": {
		Method: "POST",
		Path:   "/upsert-records",
		Body:   []string{"objectName", "externalIdField", "records", "apiVersion", "allOrNone"},
	},
}

type SalesforceExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSalesforceExecutor() *SalesforceExecutor {
	return &SalesforceExecutor{client: http.DefaultClient, baseURL: salesforceAPIBaseURL, tokenURL: "https://login.salesforce.com/services/oauth2/token"}
}

func (e *SalesforceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := salesforceRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Salesforce")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://login.salesforce.com/services/oauth2/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Salesforce", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range salesforceRequiredFields[req.ActionID] {
		if err := salesforceRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := salesforceRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := salesforcePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := salesforcePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := salesforceBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Salesforce"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Salesforce"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Salesforce"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func salesforceBuildBody(input map[string]any, route SalesforceRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func salesforceRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func salesforcePathValue(input map[string]any, name string) (string, error) {
	if err := salesforceRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
