package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	paperlessAcceptHeader      = "application/json; version=9"
	paperlessMaxDownloadBytes  = 100 << 20
	paperlessBulkDownloadBytes = 200 << 20
	paperlessFileTimeout       = 5 * time.Minute
	paperlessChatTimeout       = 3 * time.Minute
	paperlessDefaultUploadName = "document"
)

type paperlessExecutor struct {
	client        *http.Client
	uploadTransit providers.TransitUploader
	readTransit   providers.TransitReader
}

func NewPaperlessExecutor(uploadTransit providers.TransitUploader, readTransit providers.TransitReader) *paperlessExecutor {
	return &paperlessExecutor{client: http.DefaultClient, uploadTransit: uploadTransit, readTransit: readTransit}
}

type paperlessRoute struct {
	method      string
	path        string
	queryKeys   []string
	queryAll    bool
	bodyKeys    []string
	bodyAll     bool
	required    []string
	requireBody bool
	wrap        string
	wrapKey     string
	page        bool
	deleted     string
	shareURL    bool
	boolKey     string
}

var paperlessReservedQuery = map[string]bool{
	"id": true, "additional_filters": true, "full_perms": true,
}

var paperlessObjectRoutes = map[string]paperlessRoute{
	"list_tags":            {path: "/api/tags/", queryAll: true, page: true},
	"get_tag":              {path: "/api/tags/{id}/", queryKeys: []string{"full_perms"}},
	"create_tag":           {method: http.MethodPost, path: "/api/tags/", bodyAll: true},
	"update_tag":           {method: http.MethodPatch, path: "/api/tags/{id}/", bodyAll: true, requireBody: true},
	"delete_tag":           {method: http.MethodDelete, path: "/api/tags/{id}/", deleted: "id"},
	"list_correspondents":  {path: "/api/correspondents/", queryAll: true, page: true},
	"get_correspondent":    {path: "/api/correspondents/{id}/", queryKeys: []string{"full_perms"}},
	"create_correspondent": {method: http.MethodPost, path: "/api/correspondents/", bodyAll: true},
	"update_correspondent": {method: http.MethodPatch, path: "/api/correspondents/{id}/", bodyAll: true, requireBody: true},
	"delete_correspondent": {method: http.MethodDelete, path: "/api/correspondents/{id}/", deleted: "id"},
	"list_document_types":  {path: "/api/document_types/", queryAll: true, page: true},
	"get_document_type":    {path: "/api/document_types/{id}/", queryKeys: []string{"full_perms"}},
	"create_document_type": {method: http.MethodPost, path: "/api/document_types/", bodyAll: true},
	"update_document_type": {method: http.MethodPatch, path: "/api/document_types/{id}/", bodyAll: true, requireBody: true},
	"delete_document_type": {method: http.MethodDelete, path: "/api/document_types/{id}/", deleted: "id"},
	"list_storage_paths":   {path: "/api/storage_paths/", queryAll: true, page: true},
	"get_storage_path":     {path: "/api/storage_paths/{id}/", queryKeys: []string{"full_perms"}},
	"create_storage_path":  {method: http.MethodPost, path: "/api/storage_paths/", bodyAll: true},
	"update_storage_path":  {method: http.MethodPatch, path: "/api/storage_paths/{id}/", bodyAll: true, requireBody: true},
	"delete_storage_path":  {method: http.MethodDelete, path: "/api/storage_paths/{id}/", deleted: "id"},
	"list_custom_fields":   {path: "/api/custom_fields/", queryAll: true, page: true},
	"get_custom_field":     {path: "/api/custom_fields/{id}/"},
	"create_custom_field":  {method: http.MethodPost, path: "/api/custom_fields/", bodyAll: true},
	"update_custom_field":  {method: http.MethodPatch, path: "/api/custom_fields/{id}/", bodyAll: true, requireBody: true},
	"delete_custom_field":  {method: http.MethodDelete, path: "/api/custom_fields/{id}/", deleted: "id"},
	"list_saved_views":     {path: "/api/saved_views/", queryAll: true, page: true},
	"get_saved_view":       {path: "/api/saved_views/{id}/", queryKeys: []string{"full_perms"}},
	"create_saved_view":    {method: http.MethodPost, path: "/api/saved_views/", bodyAll: true},
	"update_saved_view":    {method: http.MethodPatch, path: "/api/saved_views/{id}/", bodyAll: true, requireBody: true},
	"delete_saved_view":    {method: http.MethodDelete, path: "/api/saved_views/{id}/", deleted: "id"},
	"test_storage_path":    {method: http.MethodPost, path: "/api/storage_paths/test/", bodyKeys: []string{"path", "document"}, required: []string{"path", "document"}, wrapKey: "result"},
}

var paperlessMailFields = []string{
	"name", "account", "folder", "filter_from", "filter_to", "filter_subject", "filter_body",
	"filter_attachment_filename_include", "filter_attachment_filename_exclude", "maximum_age", "action",
	"action_parameter", "assign_title_from", "assign_tags", "assign_correspondent_from", "assign_correspondent",
	"assign_document_type", "assign_owner_from_rule", "order", "attachment_type", "consumption_scope",
	"pdf_layout", "enabled", "stop_processing", "owner", "set_permissions",
	"imap_server", "imap_port", "imap_security", "username", "password", "character_set", "is_token",
	"account_type", "expiration",
}

var paperlessMailRoutes = map[string]paperlessRoute{
	"list_mail_accounts":   {path: "/api/mail_accounts/", queryKeys: []string{"page", "page_size", "full_perms"}, queryAll: true, page: true},
	"get_mail_account":     {path: "/api/mail_accounts/{id}/", queryKeys: []string{"full_perms"}},
	"create_mail_account":  {method: http.MethodPost, path: "/api/mail_accounts/", bodyKeys: paperlessMailFields},
	"update_mail_account":  {method: http.MethodPatch, path: "/api/mail_accounts/{id}/", bodyKeys: paperlessMailFields, requireBody: true},
	"delete_mail_account":  {method: http.MethodDelete, path: "/api/mail_accounts/{id}/", deleted: "id"},
	"process_mail_account": {method: http.MethodPost, path: "/api/mail_accounts/{id}/process/"},
	"list_mail_rules":      {path: "/api/mail_rules/", queryKeys: []string{"page", "page_size", "full_perms"}, queryAll: true, page: true},
	"get_mail_rule":        {path: "/api/mail_rules/{id}/", queryKeys: []string{"full_perms"}},
	"create_mail_rule":     {method: http.MethodPost, path: "/api/mail_rules/", bodyKeys: paperlessMailFields},
	"update_mail_rule":     {method: http.MethodPatch, path: "/api/mail_rules/{id}/", bodyKeys: paperlessMailFields, requireBody: true},
	"delete_mail_rule":     {method: http.MethodDelete, path: "/api/mail_rules/{id}/", deleted: "id"},
	"list_processed_mail":  {path: "/api/processed_mail/", queryKeys: []string{"page", "page_size", "ordering", "rule", "status"}, queryAll: true, page: true},
	"get_processed_mail":   {path: "/api/processed_mail/{id}/"},
}

var paperlessShareLinkRoutes = map[string]paperlessRoute{
	"list_share_links":          {path: "/api/share_links/", queryAll: true, page: true, shareURL: true},
	"get_share_link":            {path: "/api/share_links/{id}/", shareURL: true},
	"create_share_link":         {method: http.MethodPost, path: "/api/share_links/", bodyKeys: []string{"document", "file_version", "expiration"}, required: []string{"document"}, shareURL: true},
	"delete_share_link":         {method: http.MethodDelete, path: "/api/share_links/{id}/", deleted: "id"},
	"list_share_link_bundles":   {path: "/api/share_link_bundles/", queryAll: true, page: true, shareURL: true},
	"get_share_link_bundle":     {path: "/api/share_link_bundles/{id}/", shareURL: true},
	"create_share_link_bundle":  {method: http.MethodPost, path: "/api/share_link_bundles/", bodyKeys: []string{"document_ids", "file_version", "expiration_days"}, shareURL: true},
	"rebuild_share_link_bundle": {method: http.MethodPost, path: "/api/share_link_bundles/{id}/rebuild/", shareURL: true},
	"delete_share_link_bundle":  {method: http.MethodDelete, path: "/api/share_link_bundles/{id}/", deleted: "id"},
}

var paperlessSystemRoutes = map[string]paperlessRoute{
	"get_statistics":      {path: "/api/statistics/"},
	"get_system_status":   {path: "/api/status/"},
	"get_remote_version":  {path: "/api/remote_version/"},
	"get_ui_settings":     {path: "/api/ui_settings/"},
	"list_logs":           {path: "/api/logs/", wrap: "logs"},
	"get_log":             {path: "/api/logs/{name}/", queryKeys: []string{"limit"}, wrap: "lines"},
	"autocomplete_search": {path: "/api/search/autocomplete/", queryKeys: []string{"term", "limit"}, required: []string{"term"}, wrap: "terms"},
}

var paperlessTaskFilterFields = []string{
	"task_id", "name", "result", "task_type", "trigger_source", "acknowledged",
	"owner", "date_created_after", "date_created_before",
}

var paperlessTaskRoutes = map[string]paperlessRoute{
	"list_tasks":             {path: "/api/tasks/", queryKeys: append(append([]string{"page", "page_size", "ordering"}, paperlessTaskFilterFields...), "status", "is_complete"), queryAll: true, page: true},
	"get_task_by_id":         {path: "/api/tasks/{id}/"},
	"get_task_summary":       {path: "/api/tasks/summary/", queryKeys: []string{"days"}, wrap: "summary"},
	"get_task_status_counts": {path: "/api/tasks/status_counts/", queryKeys: paperlessTaskFilterFields, queryAll: true},
	"list_active_tasks":      {path: "/api/tasks/active/", wrap: "tasks"},
}

var paperlessUserRoutes = map[string]paperlessRoute{
	"list_users":     {path: "/api/users/", queryAll: true, page: true},
	"get_user":       {path: "/api/users/{id}/", wrapKey: "user"},
	"create_user":    {method: http.MethodPost, path: "/api/users/", bodyKeys: []string{"username", "email", "password", "first_name", "last_name", "is_staff", "is_active", "is_superuser", "groups", "user_permissions"}, required: []string{"username"}, wrapKey: "user"},
	"update_user":    {method: http.MethodPatch, path: "/api/users/{id}/", bodyKeys: []string{"username", "email", "password", "first_name", "last_name", "is_staff", "is_active", "is_superuser", "groups", "user_permissions"}, requireBody: true, wrapKey: "user"},
	"delete_user":    {method: http.MethodDelete, path: "/api/users/{id}/", deleted: "id"},
	"list_groups":    {path: "/api/groups/", queryAll: true, page: true},
	"get_group":      {path: "/api/groups/{id}/", wrapKey: "group"},
	"create_group":   {method: http.MethodPost, path: "/api/groups/", bodyKeys: []string{"name", "permissions"}, required: []string{"name"}, wrapKey: "group"},
	"update_group":   {method: http.MethodPatch, path: "/api/groups/{id}/", bodyKeys: []string{"name", "permissions"}, requireBody: true, wrapKey: "group"},
	"delete_group":   {method: http.MethodDelete, path: "/api/groups/{id}/", deleted: "id"},
	"get_profile":    {path: "/api/profile/"},
	"update_profile": {method: http.MethodPatch, path: "/api/profile/", bodyKeys: []string{"email", "password", "first_name", "last_name"}, requireBody: true},
}

var paperlessWorkflowWriteFields = map[string][]string{
	"workflows":         {"name", "order", "enabled", "triggers", "actions"},
	"workflow_triggers": {"type", "sources", "filter_path", "filter_filename", "filter_mailrule", "matching_algorithm", "match", "is_insensitive", "filter_has_tags", "filter_has_all_tags", "filter_has_not_tags", "filter_custom_field_query", "filter_has_any_correspondents", "filter_has_not_correspondents", "filter_has_any_document_types", "filter_has_not_document_types", "filter_has_any_storage_paths", "filter_has_not_storage_paths", "filter_has_correspondent", "filter_has_document_type", "filter_has_storage_path", "schedule_offset_days", "schedule_is_recurring", "schedule_recurring_interval_days", "schedule_date_field", "schedule_date_custom_field"},
	"workflow_actions":  {"type", "assign_title", "assign_tags", "assign_correspondent", "assign_document_type", "assign_storage_path", "assign_owner", "assign_view_users", "assign_view_groups", "assign_change_users", "assign_change_groups", "assign_custom_fields", "assign_custom_fields_values", "remove_all_tags", "remove_tags", "remove_all_correspondents", "remove_correspondents", "remove_all_document_types", "remove_document_types", "remove_all_storage_paths", "remove_storage_paths", "remove_custom_fields", "remove_all_custom_fields", "remove_all_owners", "remove_owners", "remove_all_permissions", "remove_view_users", "remove_view_groups", "remove_change_users", "remove_change_groups", "email", "webhook", "passwords", "ai_suggestion_fields", "ai_create_missing", "ai_overwrite_existing"},
}

func buildPaperlessRoutes() map[string]paperlessRoute {
	routes := map[string]paperlessRoute{
		"get_document":                  {path: "/api/documents/{id}/", queryKeys: []string{"full_perms", "fields", "version"}},
		"update_document":               {method: http.MethodPatch, path: "/api/documents/{id}/", queryKeys: []string{"version"}, bodyKeys: []string{"title", "content", "correspondent", "document_type", "storage_path", "tags", "created", "archive_serial_number", "custom_fields", "remove_inbox_tags", "owner", "set_permissions"}, requireBody: true},
		"delete_document":               {method: http.MethodDelete, path: "/api/documents/{id}/", deleted: "document_id"},
		"get_document_metadata":         {path: "/api/documents/{id}/metadata/", queryKeys: []string{"version"}},
		"get_document_suggestions":      {path: "/api/documents/{id}/suggestions/"},
		"get_document_ai_suggestions":   {path: "/api/documents/{id}/ai_suggestions/"},
		"list_document_notes":           {path: "/api/documents/{id}/notes/", wrap: "notes"},
		"add_document_note":             {method: http.MethodPost, path: "/api/documents/{id}/notes/", bodyKeys: []string{"note"}, required: []string{"note"}, wrap: "notes"},
		"list_document_share_links":     {path: "/api/documents/{id}/share_links/", wrap: "share_links"},
		"get_document_history":          {path: "/api/documents/{id}/history/", wrap: "entries"},
		"delete_document_version":       {method: http.MethodDelete, path: "/api/documents/{id}/versions/{version_id}/"},
		"update_document_version_label": {method: http.MethodPatch, path: "/api/documents/{id}/versions/{version_id}/", bodyKeys: []string{"version_label"}},
		"list_trash":                    {path: "/api/trash/", queryKeys: []string{"page", "page_size", "full_perms"}, page: true},
	}
	for _, group := range []map[string]paperlessRoute{
		paperlessObjectRoutes, paperlessMailRoutes, paperlessShareLinkRoutes,
		paperlessSystemRoutes, paperlessTaskRoutes, paperlessUserRoutes,
	} {
		for key, route := range group {
			routes[key] = route
		}
	}
	for resource, fields := range paperlessWorkflowWriteFields {
		singular := strings.TrimSuffix(resource, "s")
		collection := "/api/" + resource + "/"
		routes["list_"+resource] = paperlessRoute{path: collection, queryAll: true, page: true}
		routes["get_"+singular] = paperlessRoute{path: collection + "{id}/"}
		routes["create_"+singular] = paperlessRoute{method: http.MethodPost, path: collection, bodyKeys: fields}
		routes["update_"+singular] = paperlessRoute{method: http.MethodPatch, path: collection + "{id}/", bodyKeys: fields, requireBody: true}
		routes["delete_"+singular] = paperlessRoute{method: http.MethodDelete, path: collection + "{id}/", deleted: "id"}
	}

	return routes
}

var paperlessRoutes = buildPaperlessRoutes()

var paperlessDocumentSearchFields = []string{"query", "text", "title_search", "more_like_id"}

var paperlessListDocumentsQuery = []string{
	"page", "page_size", "ordering", "truncate_content", "fields", "full_perms",
	"include_selection_data", "query", "text", "title_search", "more_like_id",
	"id", "id__in", "title__istartswith", "title__iendswith", "title__icontains", "title__iexact",
	"archive_serial_number", "archive_serial_number__gt", "archive_serial_number__gte",
	"archive_serial_number__lt", "archive_serial_number__lte", "archive_serial_number__isnull",
	"created__year", "created__month", "created__day", "created__gt", "created__gte",
	"created__lt", "created__lte", "created__date__gt", "created__date__gte",
	"created__date__lt", "created__date__lte", "added__year", "added__month", "added__day",
	"added__date__gt", "added__date__gte", "added__date__lt", "added__date__lte",
	"added__gt", "added__gte", "added__lt", "added__lte", "modified__year", "modified__month",
	"modified__day", "modified__date__gt", "modified__date__gte", "modified__date__lt",
	"modified__date__lte", "modified__gt", "modified__gte", "modified__lt", "modified__lte",
	"correspondent__id", "correspondent__isnull", "document_type__id", "document_type__isnull",
	"storage_path__id", "storage_path__isnull", "tags__id__all", "tags__id__any",
	"custom_field__id", "custom_field__value__icontains", "owner__id", "owner__isnull",
	"is_inbox_trash", "checksum", "custom_fields", "custom_field_query",
}

func (e *paperlessExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "paperless_ngx.")
	if action == req.ActionID {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey   string         `json:"apiKey"`
		BaseURL  string         `json:"baseUrl"`
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Paperless-ngx Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	baseURL, err := paperlessBaseURL(credential.BaseURL, credential.Metadata)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	session := paperlessSession{ctx: ctx, executor: e, secret: secret, baseURL: baseURL, req: req, input: input}

	switch action {
	case "list_documents", "download_document", "get_document_thumbnail", "add_document_note",
		"delete_document_note", "email_document", "email_documents", "upload_document",
		"update_document_version", "get_document_root", "get_next_asn", "get_selection_data",
		"bulk_edit_documents", "delete_documents", "reprocess_documents", "rotate_documents",
		"merge_documents", "merge_documents_as_versions", "edit_document_pdf",
		"remove_document_password", "bulk_download_documents", "restore_trash_documents",
		"empty_trash", "chat_with_documents", "bulk_edit_objects", "test_mail_account",
		"bulk_delete_processed_mail", "update_ui_settings", "get_application_config",
		"update_application_config", "global_search", "get_task", "acknowledge_tasks",
		"run_task", "deactivate_user_totp":
		return paperlessSpecialActions[action](session)
	}
	route, ok := paperlessRoutes[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	for _, name := range route.required {
		if _, err := paperlessInputID(input, name); err != nil {
			return nil, err
		}
	}
	for name := range paperlessPathPlaceholders(route.path) {
		if _, err := paperlessInputID(input, name); err != nil {
			return nil, err
		}
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	path := paperlessExpandPath(route.path, input)
	query := paperlessQuery(input, route.queryKeys, route.queryAll)
	target := baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		"Authorization": "Token " + secret,
		"accept":        paperlessAcceptHeader,
	}
	var body any
	if len(route.bodyKeys) > 0 || route.bodyAll {
		body = paperlessBody(input, route.bodyKeys, route.bodyAll)
		if route.requireBody && len(body.(map[string]any)) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one field to update is required.")
		}
		if len(body.(map[string]any)) > 0 {
			headers["content-type"] = "application/json"
		} else {
			body = nil
		}
	}
	if action == "create_mail_rule" || action == "update_mail_rule" {
		if err := paperlessCheckMailRuleAction(paperlessBody(input, route.bodyKeys, false)); err != nil {
			return nil, err
		}
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers, Body: body}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(paperlessStatusError(status, raw), secret)
	}
	if route.deleted != "" {
		id, _ := providers.ProviderInteger(input["id"])
		return map[string]any{"success": true, route.deleted: id}, nil
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		payload, err = providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid JSON payload."), secret)
		}
	}
	if route.boolKey != "" {
		record, _ := payload.(map[string]any)
		return map[string]any{route.boolKey: record["success"] == true}, nil
	}
	if route.wrap != "" {
		items, ok := payload.([]any)
		if !ok {
			if record, isObject := payload.(map[string]any); isObject {
				if items, ok = record["error"].([]any); ok {
					return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx could not process the note request."), secret)
				}
			}
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid %s response.", route.wrap), secret)
		}
		return map[string]any{route.wrap: items}, nil
	}
	if route.page {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid list response."), secret)
		}
		return paperlessNormalizePage(record, route.shareURL, baseURL), nil
	}
	if route.shareURL {
		record, _ := payload.(map[string]any)
		return paperlessWithShareURL(record, baseURL), nil
	}
	if route.wrapKey != "" {
		if record, ok := payload.(map[string]any); ok {
			return map[string]any{route.wrapKey: record}, nil
		}
		return map[string]any{route.wrapKey: payload}, nil
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}

	return map[string]any{"result": payload}, nil
}

type paperlessSession struct {
	ctx      context.Context
	executor *paperlessExecutor
	secret   string
	baseURL  string
	req      contract.ExecuteRequest
	input    map[string]any
}

type paperlessActionFunc func(paperlessSession) (any, error)

func buildPaperlessSpecialActions() map[string]paperlessActionFunc {
	return map[string]paperlessActionFunc{
		"list_documents":              paperlessListDocuments,
		"download_document":           paperlessDownloadDocument,
		"get_document_thumbnail":      paperlessDocumentThumbnail,
		"add_document_note":           paperlessAddDocumentNote,
		"delete_document_note":        paperlessDeleteDocumentNote,
		"email_document":              paperlessEmailDocument,
		"email_documents":             paperlessEmailDocuments,
		"upload_document":             paperlessUploadDocument,
		"update_document_version":     paperlessUpdateDocumentVersion,
		"get_document_root":           paperlessDocumentRoot,
		"get_next_asn":                paperlessNextASN,
		"get_selection_data":          paperlessSelectionData,
		"bulk_edit_documents":         paperlessBulkEditDocuments,
		"delete_documents":            paperlessDeleteDocuments,
		"reprocess_documents":         paperlessReprocessDocuments,
		"rotate_documents":            paperlessRotateDocuments,
		"merge_documents":             paperlessMergeDocuments,
		"merge_documents_as_versions": paperlessMergeDocumentsAsVersions,
		"edit_document_pdf":           paperlessEditDocumentPDF,
		"remove_document_password":    paperlessRemoveDocumentPassword,
		"bulk_download_documents":     paperlessBulkDownloadDocuments,
		"restore_trash_documents":     paperlessRestoreTrashDocuments,
		"empty_trash":                 paperlessEmptyTrash,
		"chat_with_documents":         paperlessChatWithDocuments,
		"bulk_edit_objects":           paperlessBulkEditObjects,
		"test_mail_account":           paperlessTestMailAccount,
		"bulk_delete_processed_mail":  paperlessBulkDeleteProcessedMail,
		"update_ui_settings":          paperlessUpdateUISettings,
		"get_application_config":      paperlessGetApplicationConfig,
		"update_application_config":   paperlessUpdateApplicationConfig,
		"global_search":               paperlessGlobalSearch,
		"get_task":                    paperlessGetTask,
		"acknowledge_tasks":           paperlessAcknowledgeTasks,
		"run_task":                    paperlessRunTask,
		"deactivate_user_totp":        paperlessDeactivateUserTOTP,
	}
}

var paperlessSpecialActions = buildPaperlessSpecialActions()

func (s paperlessSession) request(method, path string, query url.Values, body any, timeout time.Duration) (any, []byte, error) {
	target := s.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		"Authorization": "Token " + s.secret,
		"accept":        paperlessAcceptHeader,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers, Body: body, Timeout: timeout}
	raw, status, err := providers.DoProviderCall(s.ctx, s.executor.client, call)
	if err != nil {
		return nil, nil, providers.ProviderRedactAll(err, s.secret)
	}
	if status < 200 || status >= 300 {
		return nil, nil, providers.ProviderRedactError(paperlessStatusError(status, raw), s.secret)
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		payload, err = providers.ProviderJSONValue(raw)
		if err != nil {
			payload = nil
		}
	}

	return payload, raw, nil
}

func (s paperlessSession) json(method, path string, query url.Values, body any) (map[string]any, error) {
	payload, _, err := s.request(method, path, query, body, 0)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid JSON payload."), s.secret)
	}

	return record, nil
}

func paperlessBaseURL(rawBase string, metadata map[string]any) (string, error) {
	candidate := rawBase
	if strings.TrimSpace(candidate) == "" {
		if value, ok := metadata["baseUrl"].(string); ok {
			candidate = value
		}
	}
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "The Paperless-ngx Connection baseUrl is required.")
	}
	parsed, err := url.Parse(candidate)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "The Paperless-ngx Connection baseUrl must be a clean HTTP or HTTPS URL.")
	}
	if !providers.AllowPrivateNetwork() {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "The Paperless-ngx Connection baseUrl host is not allowed.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	path = strings.TrimSuffix(path, "/api")
	path = strings.TrimRight(path, "/")

	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func paperlessPathPlaceholders(path string) map[string]bool {
	keys := map[string]bool{}
	for _, part := range strings.Split(path, "{") {
		if idx := strings.Index(part, "}"); idx > 0 {
			keys[part[:idx]] = true
		}
	}

	return keys
}

func paperlessExpandPath(path string, input map[string]any) string {
	for key := range paperlessPathPlaceholders(path) {
		path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(providers.ProviderStringValue(input[key])))
	}

	return path
}

func paperlessQuery(input map[string]any, keys []string, all bool) url.Values {
	query := url.Values{}
	if all {
		for key, value := range input {
			if paperlessReservedQuery[key] || value == nil {
				continue
			}
			query.Set(key, providers.ProviderStringValue(value))
		}
	} else {
		for _, key := range keys {
			if value, present := input[key]; present && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	if filters, ok := input["additional_filters"].(map[string]any); ok {
		for key, value := range filters {
			if value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	return query
}

func paperlessBody(input map[string]any, keys []string, all bool) map[string]any {
	body := map[string]any{}
	if all {
		reserved := map[string]bool{"id": true, "additional_filters": true, "full_perms": true, "fields": true, "version": true}
		for key, value := range input {
			if !reserved[key] && value != nil {
				body[key] = value
			}
		}
		return body
	}
	for _, key := range keys {
		if value, present := input[key]; present && value != nil {
			body[key] = value
		}
	}

	return body
}

func paperlessNormalizePage(record map[string]any, shareURL bool, baseURL string) map[string]any {
	out := map[string]any{}
	for key, value := range record {
		out[key] = value
	}
	items, _ := record["results"].([]any)
	if items == nil {
		items = []any{}
	}
	if shareURL {
		augmented := make([]any, 0, len(items))
		for _, item := range items {
			if object, ok := item.(map[string]any); ok {
				augmented = append(augmented, paperlessWithShareURL(object, baseURL))
				continue
			}
			augmented = append(augmented, item)
		}
		items = augmented
	}
	out["results"] = items
	if _, ok := record["count"]; !ok {
		out["count"] = len(items)
	}
	if _, ok := record["next"]; !ok {
		out["next"] = nil
	}
	if _, ok := record["previous"]; !ok {
		out["previous"] = nil
	}

	return out
}

func paperlessWithShareURL(record map[string]any, baseURL string) any {
	if record == nil {
		return nil
	}
	out := map[string]any{}
	for key, value := range record {
		out[key] = value
	}
	if slug := providers.ProviderOptionalString(record, "slug"); slug != "" {
		out["share_url"] = baseURL + "/share/" + providers.JSEncode(slug)
	}

	return out
}

func paperlessStatusError(status int, raw []byte) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = providers.ProviderErrorMessage(raw)
	}
	if status == http.StatusNotAcceptable {
		return contract.Errorf(contract.ErrInvalidInput, "Paperless-ngx instance does not support the required API version: %s", message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func paperlessInputID(input map[string]any, name string) (string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	text := providers.ProviderStringValue(value)
	if strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return text, nil
}

func paperlessDocumentID(input map[string]any) (string, error) {
	return paperlessInputID(input, "id")
}

func paperlessDocumentIDs(input map[string]any) ([]any, error) {
	items, ok := input["documents"].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "documents must contain at least one id.")
	}

	return items, nil
}

func paperlessSelection(input map[string]any) (map[string]any, error) {
	selection := map[string]any{}
	if value, ok := input["all"]; ok {
		selection["all"] = value
	}
	if value, ok := input["documents"]; ok {
		selection["documents"] = value
	}
	if value, ok := input["filters"]; ok {
		selection["filters"] = value
	}
	if selection["all"] != true {
		if items, ok := selection["documents"].([]any); !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "documents is required unless all is true.")
		}
	}

	return selection, nil
}

func paperlessPostOperation(s paperlessSession, operation string, body map[string]any) (map[string]any, error) {
	return s.json(http.MethodPost, "/api/documents/"+operation+"/", nil, body)
}

func paperlessPostTrash(s paperlessSession, body map[string]any) (map[string]any, error) {
	return s.json(http.MethodPost, "/api/trash/", nil, body)
}

func paperlessCheckMailRuleAction(body map[string]any) error {
	action, _ := body["action"].(string)
	if action == "" {
		return nil
	}
	parameter, _ := body["action_parameter"].(string)
	switch action {
	case "tag", "assign_tag":
		if parameter == "" {
			return contract.Errorf(contract.ErrInvalidInput, "action_parameter is required for action %s.", action)
		}
	}

	return nil
}

func paperlessListDocuments(s paperlessSession) (any, error) {
	active := 0
	for _, key := range paperlessDocumentSearchFields {
		if s.input[key] != nil {
			active++
		}
	}
	if active > 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Specify only one document search parameter.")
	}
	query := url.Values{}
	for _, key := range paperlessListDocumentsQuery {
		if value, present := s.input[key]; present && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	if filters, ok := s.input["additional_filters"].(map[string]any); ok {
		for key, value := range filters {
			if value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	record, err := s.json(http.MethodGet, "/api/documents/", query, nil)
	if err != nil {
		return nil, err
	}

	return paperlessNormalizePage(record, false, s.baseURL), nil
}

func paperlessDocumentRoot(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	record, err := s.json(http.MethodGet, "/api/documents/"+providers.JSEncode(id)+"/root/", nil, nil)
	if err != nil {
		return nil, err
	}
	rootID, _ := providers.ProviderInteger(record["root_id"])

	return map[string]any{"root_id": rootID}, nil
}

func paperlessNextASN(s paperlessSession) (any, error) {
	_, raw, err := s.request(http.MethodGet, "/api/documents/next_asn/", nil, nil, 0)
	if err != nil {
		return nil, err
	}
	value, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid next ASN."), s.secret)
	}

	return map[string]any{"next_asn": value}, nil
}

func paperlessAddDocumentNote(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	note, err := providers.ProviderInputString(s.input, "note")
	if err != nil {
		return nil, err
	}
	payload, _, err := s.request(http.MethodPost, "/api/documents/"+providers.JSEncode(id)+"/notes/", nil, map[string]any{"note": note}, 0)
	if err != nil {
		return nil, err
	}
	notes, ok := payload.([]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid notes response."), s.secret)
	}

	return map[string]any{"notes": notes}, nil
}

func paperlessDeleteDocumentNote(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	noteID, err := paperlessInputID(s.input, "note_id")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("id", noteID)
	payload, _, err := s.request(http.MethodDelete, "/api/documents/"+providers.JSEncode(id)+"/notes/", query, nil, 0)
	if err != nil {
		return nil, err
	}
	notes, ok := payload.([]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid notes response."), s.secret)
	}

	return map[string]any{"success": true, "note_id": noteID, "notes": notes}, nil
}

func paperlessEmailBody(input map[string]any, documents []any) (map[string]any, error) {
	addresses, err := providers.ProviderInputStrings(input, "addresses")
	if err != nil || len(addresses) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "addresses must contain at least one email.")
	}
	subject, err := providers.ProviderInputString(input, "subject")
	if err != nil {
		return nil, err
	}
	message, err := providers.ProviderInputString(input, "message")
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"documents": documents,
		"addresses": strings.Join(addresses, ","),
		"subject":   subject,
		"message":   message,
	}
	if value, ok := input["use_archive_version"]; ok && value != nil {
		body["use_archive_version"] = value
	}

	return body, nil
}

func paperlessEmailDocument(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	body, err := paperlessEmailBody(s.input, []any{id})
	if err != nil {
		return nil, err
	}

	return s.json(http.MethodPost, "/api/documents/email/", nil, body)
}

func paperlessEmailDocuments(s paperlessSession) (any, error) {
	documents, err := paperlessDocumentIDs(s.input)
	if err != nil {
		return nil, err
	}
	body, err := paperlessEmailBody(s.input, documents)
	if err != nil {
		return nil, err
	}

	return s.json(http.MethodPost, "/api/documents/email/", nil, body)
}

func paperlessBulkEditDocuments(s paperlessSession) (any, error) {
	selection, err := paperlessSelection(s.input)
	if err != nil {
		return nil, err
	}
	method, err := providers.ProviderInputString(s.input, "method")
	if err != nil {
		return nil, err
	}
	parameters, _ := s.input["parameters"].(map[string]any)
	if parameters == nil {
		parameters = map[string]any{}
	}
	body := map[string]any{}
	for key, value := range selection {
		body[key] = value
	}
	body["method"] = method
	body["parameters"] = parameters

	return paperlessPostOperation(s, "bulk_edit", body)
}

func paperlessDeleteDocuments(s paperlessSession) (any, error) {
	selection, err := paperlessSelection(s.input)
	if err != nil {
		return nil, err
	}

	return paperlessPostOperation(s, "delete", selection)
}

func paperlessReprocessDocuments(s paperlessSession) (any, error) {
	selection, err := paperlessSelection(s.input)
	if err != nil {
		return nil, err
	}
	if value, ok := s.input["remote_ocr"]; ok && value != nil {
		selection["remote_ocr"] = value
	}

	return paperlessPostOperation(s, "reprocess", selection)
}

func paperlessRotateDocuments(s paperlessSession) (any, error) {
	selection, err := paperlessSelection(s.input)
	if err != nil {
		return nil, err
	}
	degrees, ok, err := providers.ProviderOptionalInt(s.input, "degrees")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "degrees must be an integer.")
	}
	body := map[string]any{"degrees": degrees}
	for key, value := range selection {
		body[key] = value
	}
	if value, ok := s.input["source_mode"]; ok && value != nil {
		body["source_mode"] = value
	}

	return paperlessPostOperation(s, "rotate", body)
}

func paperlessMergeDocuments(s paperlessSession) (any, error) {
	documents, err := paperlessDocumentIDs(s.input)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"documents": documents}
	for _, key := range []string{"metadata_document_id", "delete_originals", "archive_fallback", "source_mode"} {
		if value, ok := s.input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return paperlessPostOperation(s, "merge", body)
}

func paperlessMergeDocumentsAsVersions(s paperlessSession) (any, error) {
	documents, err := paperlessDocumentIDs(s.input)
	if err != nil {
		return nil, err
	}
	rootID, ok, err := providers.ProviderOptionalInt(s.input, "root_document_id")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "root_document_id must be an integer.")
	}
	if len(documents) < 2 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "documents must contain at least two ids.")
	}
	found := false
	for _, item := range documents {
		if n, ok := providers.ProviderInteger(item); ok && n == rootID {
			found = true
			break
		}
	}
	if !found {
		return nil, contract.Errorf(contract.ErrInvalidInput, "root_document_id must be one of the selected documents.")
	}
	body := map[string]any{"documents": documents, "root_document_id": rootID}
	if value, ok := s.input["version_label"]; ok && value != nil {
		body["version_label"] = value
	}

	return paperlessPostOperation(s, "merge_as_versions", body)
}

func paperlessEditDocumentPDF(s paperlessSession) (any, error) {
	documents, err := paperlessDocumentIDs(s.input)
	if err != nil {
		return nil, err
	}
	operations, ok := s.input["operations"].([]any)
	if !ok || len(operations) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "operations must contain at least one page entry.")
	}
	body := map[string]any{"documents": documents, "operations": operations}
	for _, key := range []string{"update_document", "include_metadata", "delete_original", "source_mode"} {
		if value, ok := s.input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return paperlessPostOperation(s, "edit_pdf", body)
}

func paperlessRemoveDocumentPassword(s paperlessSession) (any, error) {
	documents, err := paperlessDocumentIDs(s.input)
	if err != nil {
		return nil, err
	}
	password, err := providers.ProviderInputString(s.input, "password")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"documents": documents, "password": password}
	for _, key := range []string{"update_document", "include_metadata", "delete_original", "source_mode"} {
		if value, ok := s.input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return paperlessPostOperation(s, "remove_password", body)
}

func paperlessSelectionData(s paperlessSession) (any, error) {
	documents, err := paperlessDocumentIDs(s.input)
	if err != nil {
		return nil, err
	}

	return paperlessPostOperation(s, "selection_data", map[string]any{"documents": documents})
}

func paperlessRestoreTrashDocuments(s paperlessSession) (any, error) {
	documents, err := paperlessDocumentIDs(s.input)
	if err != nil {
		return nil, err
	}

	return paperlessPostTrash(s, map[string]any{"action": "restore", "documents": documents})
}

func paperlessEmptyTrash(s paperlessSession) (any, error) {
	body := map[string]any{"action": "empty"}
	if value, ok := s.input["documents"]; ok && value != nil {
		body["documents"] = value
	}

	return paperlessPostTrash(s, body)
}

func paperlessChatWithDocuments(s paperlessSession) (any, error) {
	q, err := providers.ProviderInputString(s.input, "q")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"q": q}
	if value, ok := s.input["document_id"]; ok && value != nil {
		body["document_id"] = value
	}
	_, raw, err := s.request(http.MethodPost, "/api/documents/chat/", nil, body, paperlessChatTimeout)
	if err != nil {
		return nil, err
	}

	return map[string]any{"answer": string(raw)}, nil
}

func paperlessBulkEditObjects(s paperlessSession) (any, error) {
	objectType, err := providers.ProviderInputString(s.input, "object_type")
	if err != nil {
		return nil, err
	}
	operation, err := providers.ProviderInputString(s.input, "operation")
	if err != nil {
		return nil, err
	}
	all := s.input["all"] == true
	objects, hasObjects := s.input["objects"].([]any)
	if !all && (!hasObjects || len(objects) == 0) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "objects is required unless all is true.")
	}
	if operation == "set_permissions" && s.input["owner"] == nil && s.input["permissions"] == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "set_permissions requires owner or permissions.")
	}
	body := paperlessBody(s.input, nil, true)
	body["object_type"] = objectType

	return s.json(http.MethodPost, "/api/bulk_edit_objects/", nil, body)
}

func paperlessTestMailAccount(s paperlessSession) (any, error) {
	body := paperlessBody(s.input, []string{"imap_server", "imap_port", "imap_security", "username", "password", "character_set", "is_token", "account_type", "expiration"}, false)
	record, err := s.json(http.MethodPost, "/api/mail_accounts/test/", nil, body)
	if err != nil {
		return nil, err
	}

	return map[string]any{"success": record["success"] == true}, nil
}

func paperlessBulkDeleteProcessedMail(s paperlessSession) (any, error) {
	ids, ok := s.input["mail_ids"].([]any)
	if !ok || len(ids) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "mail_ids must contain at least one id.")
	}

	return s.json(http.MethodPost, "/api/processed_mail/bulk_delete/", nil, map[string]any{"mail_ids": ids})
}

func paperlessUpdateUISettings(s paperlessSession) (any, error) {
	settings, ok := s.input["settings"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "settings must be an object.")
	}
	record, err := s.json(http.MethodPost, "/api/ui_settings/", nil, map[string]any{"settings": settings})
	if err != nil {
		return nil, err
	}

	return map[string]any{"success": record["success"] == true}, nil
}

func paperlessGetApplicationConfig(s paperlessSession) (any, error) {
	_, raw, err := s.request(http.MethodGet, "/api/config/", nil, nil, 0)
	if err != nil {
		return nil, err
	}
	var items []any
	if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned no application configuration."), s.secret)
	}
	record, ok := items[0].(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid application configuration."), s.secret)
	}

	return record, nil
}

func paperlessUpdateApplicationConfig(s paperlessSession) (any, error) {
	values, ok := s.input["values"].(map[string]any)
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "values must contain at least one field.")
	}
	if _, blocked := values["app_logo"]; blocked {
		return nil, contract.Errorf(contract.ErrInvalidInput, "app_logo cannot be changed through update_application_config.")
	}
	configID, err := paperlessInputID(s.input, "id")
	if err != nil {
		_, raw, reqErr := s.request(http.MethodGet, "/api/config/", nil, nil, 0)
		if reqErr != nil {
			return nil, reqErr
		}
		var items []any
		if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned no application configuration."), s.secret)
		}
		first, _ := items[0].(map[string]any)
		configID = providers.ProviderStringValue(first["id"])
	}
	if configID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Paperless-ngx configuration id is missing.")
	}

	return s.json(http.MethodPatch, "/api/config/"+providers.JSEncode(configID)+"/", nil, values)
}

func paperlessGlobalSearch(s paperlessSession) (any, error) {
	query, err := providers.ProviderInputString(s.input, "query")
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("query", query)
	if s.input["db_only"] == true {
		params.Set("db_only", "true")
	}

	return s.json(http.MethodGet, "/api/search/", params, nil)
}

func paperlessGetTask(s paperlessSession) (any, error) {
	taskID, err := providers.ProviderInputString(s.input, "task_id")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("task_id", taskID)
	record, err := s.json(http.MethodGet, "/api/tasks/", query, nil)
	if err != nil {
		return nil, err
	}
	results, _ := record["results"].([]any)
	if len(results) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Paperless-ngx task %s was not found.", taskID)
	}
	task, ok := results[0].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx returned an invalid task response.")
	}

	return task, nil
}

func paperlessAcknowledgeTasks(s paperlessSession) (any, error) {
	all := s.input["all"] == true
	tasks, hasTasks := s.input["tasks"].([]any)
	if all && hasTasks {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Set either all or tasks, not both.")
	}
	if !all && (!hasTasks || len(tasks) == 0) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tasks is required unless all is true.")
	}
	body := map[string]any{"all": true}
	if !all {
		body = map[string]any{"tasks": tasks}
	}
	record, err := s.json(http.MethodPost, "/api/tasks/acknowledge/", nil, body)
	if err != nil {
		return nil, err
	}
	result, _ := providers.ProviderInteger(record["result"])

	return map[string]any{"result": result}, nil
}

func paperlessRunTask(s paperlessSession) (any, error) {
	taskType, err := providers.ProviderInputString(s.input, "task_type")
	if err != nil {
		return nil, err
	}
	record, err := s.json(http.MethodPost, "/api/tasks/run/", nil, map[string]any{"task_type": taskType})
	if err != nil {
		return nil, err
	}
	taskID := providers.ProviderOptionalString(record, "task_id")
	if taskID == "" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx run_task response is missing task_id."), s.secret)
	}

	return map[string]any{"task_id": taskID}, nil
}

func paperlessDeactivateUserTOTP(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	payload, _, err := s.request(http.MethodPost, "/api/users/"+providers.JSEncode(id)+"/deactivate_totp/", nil, nil, 0)
	if err != nil {
		return nil, err
	}
	deactivated, _ := payload.(bool)

	return map[string]any{"deactivated": deactivated}, nil
}

func (e *paperlessExecutor) storeTransit(s paperlessSession, filename, mimeType string, content []byte) (any, error) {
	if e.uploadTransit == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Transit file storage is not enabled.")
	}
	if s.req.Token == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "File downloads require an execution token.")
	}
	record, err := e.uploadTransit(s.ctx, s.req.Token, filename, content, mimeType)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(record.ID, 10)

	return map[string]any{
		"fileId": id, "downloadUrl": "/v1/files/" + id,
		"sizeBytes": record.Size, "name": record.Filename, "mimeType": mimeType,
	}, nil
}

func (e *paperlessExecutor) downloadToTransit(s paperlessSession, method, path string, query url.Values, body any, filename, mimeType string, maxBytes int64, timeout time.Duration) (any, error) {
	target := s.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{"Authorization": "Token " + s.secret, "accept": "*/*"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(s.ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
		Timeout: timeout, MaxResponseBytes: maxBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, s.secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(paperlessStatusError(status, raw), s.secret)
	}
	return e.storeTransit(s, filename, mimeType, raw)
}

func paperlessDownloadDocument(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if s.input["original"] == true {
		query.Set("original", "true")
	}
	if s.input["follow_formatting"] == true {
		query.Set("follow_formatting", "true")
	}
	if version, ok, err := providers.ProviderOptionalInt(s.input, "version"); err != nil {
		return nil, err
	} else if ok {
		query.Set("version", strconv.Itoa(version))
	}

	return s.executor.downloadToTransit(s, http.MethodGet, "/api/documents/"+providers.JSEncode(id)+"/download/", query, nil,
		"document-"+id+".pdf", "application/pdf", paperlessMaxDownloadBytes, paperlessFileTimeout)
}

func paperlessDocumentThumbnail(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if version, ok, err := providers.ProviderOptionalInt(s.input, "version"); err != nil {
		return nil, err
	} else if ok {
		query.Set("version", strconv.Itoa(version))
	}

	return s.executor.downloadToTransit(s, http.MethodGet, "/api/documents/"+providers.JSEncode(id)+"/thumb/", query, nil,
		"document-"+id+"-thumbnail.webp", "image/webp", paperlessMaxDownloadBytes, paperlessFileTimeout)
}

func paperlessBulkDownloadDocuments(s paperlessSession) (any, error) {
	selection, err := paperlessSelection(s.input)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, value := range selection {
		body[key] = value
	}
	for _, key := range []string{"content", "compression", "follow_formatting"} {
		if value, ok := s.input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return s.executor.downloadToTransit(s, http.MethodPost, "/api/documents/bulk_download/", nil, body,
		"documents.zip", "application/zip", paperlessBulkDownloadBytes, paperlessFileTimeout)
}

func (e *paperlessExecutor) readFilePart(s paperlessSession, value any, filename string) (providers.MultipartPart, error) {
	if e.readTransit == nil {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "Transit file storage is not enabled.")
	}
	if s.req.Token == nil {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "File uploads require an execution token.")
	}
	file, ok := value.(map[string]any)
	if !ok {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
	}
	fileID := providers.ProviderOptionalString(file, "fileId")
	if fileID == "" {
		fileID = providers.ProviderStringValue(file["fileId"])
	}
	id, err := strconv.ParseInt(strings.TrimSpace(fileID), 10, 64)
	if err != nil || id < 1 {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "file.fileId must be a positive integer.")
	}
	record, content, err := e.readTransit(s.ctx, s.req.Token, id)
	if err != nil {
		return providers.MultipartPart{}, err
	}
	if len(content) == 0 {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "file is empty.")
	}
	if filename == "" {
		filename = providers.ProviderOptionalString(file, "name")
	}
	if filename == "" && record != nil {
		filename = record.Filename
	}
	if filename == "" {
		filename = paperlessDefaultUploadName
	}
	mimeType := providers.ProviderOptionalString(file, "mimeType")
	if mimeType == "" && record != nil && record.Mime != nil {
		mimeType = *record.Mime
	}

	return providers.MultipartPart{Name: "document", FileName: filename, ContentType: mimeType, Content: content}, nil
}

func (e *paperlessExecutor) postMultipart(s paperlessSession, path string, form *providers.MultipartBody) (any, error) {
	call := providers.ProviderCall{
		Method:    http.MethodPost,
		URL:       s.baseURL + path,
		Headers:   map[string]string{"Authorization": "Token " + s.secret, "accept": paperlessAcceptHeader},
		Multipart: form,
		Timeout:   paperlessFileTimeout,
	}
	raw, status, err := providers.DoProviderCall(s.ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, s.secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(paperlessStatusError(status, raw), s.secret)
	}
	taskID := strings.TrimSpace(string(raw))
	taskID = strings.Trim(taskID, `"`)
	if taskID == "" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperless-ngx did not return a consumption task id."), s.secret)
	}

	return map[string]any{"task_id": taskID}, nil
}

func paperlessUploadDocument(s paperlessSession) (any, error) {
	part, err := s.executor.readFilePart(s, s.input["file"], providers.ProviderOptionalString(s.input, "fileName"))
	if err != nil {
		return nil, err
	}
	form := &providers.MultipartBody{Parts: []providers.MultipartPart{part}}
	appendText := func(name string) {
		if value := providers.ProviderOptionalString(s.input, name); value != "" {
			form.Parts = append(form.Parts, providers.MultipartPart{Name: name, Content: []byte(value)})
		}
	}
	appendText("title")
	appendText("created")
	for _, key := range []string{"correspondent", "document_type", "storage_path"} {
		if value, ok := s.input[key]; ok && value != nil {
			form.Parts = append(form.Parts, providers.MultipartPart{Name: key, Content: []byte(providers.ProviderStringValue(value))})
		}
	}
	if tags, ok := s.input["tags"].([]any); ok {
		for _, tag := range tags {
			form.Parts = append(form.Parts, providers.MultipartPart{Name: "tags", Content: []byte(providers.ProviderStringValue(tag))})
		}
	}
	if asn, ok, err := providers.ProviderOptionalInt(s.input, "archive_serial_number"); err != nil {
		return nil, err
	} else if ok {
		form.Parts = append(form.Parts, providers.MultipartPart{Name: "archive_serial_number", Content: []byte(strconv.Itoa(asn))})
	}
	if fields, ok := s.input["custom_fields"].([]any); ok && len(fields) > 0 {
		mapping := map[string]any{}
		for _, item := range fields {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "custom_fields must contain objects with field and value.")
			}
			mapping[providers.ProviderStringValue(record["field"])] = record["value"]
		}
		encoded, _ := json.Marshal(mapping)
		form.Parts = append(form.Parts, providers.MultipartPart{Name: "custom_fields", Content: encoded})
	}

	return s.executor.postMultipart(s, "/api/documents/post_document/", form)
}

func paperlessUpdateDocumentVersion(s paperlessSession) (any, error) {
	id, err := paperlessDocumentID(s.input)
	if err != nil {
		return nil, err
	}
	part, err := s.executor.readFilePart(s, s.input["file"], "")
	if err != nil {
		return nil, err
	}
	form := &providers.MultipartBody{Parts: []providers.MultipartPart{part}}
	if label := providers.ProviderOptionalString(s.input, "version_label"); label != "" {
		form.Parts = append(form.Parts, providers.MultipartPart{Name: "version_label", Content: []byte(label)})
	}

	return s.executor.postMultipart(s, "/api/documents/"+providers.JSEncode(id)+"/update_version/", form)
}
