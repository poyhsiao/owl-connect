package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const feishuAPIBaseURL = "https://open.feishu.cn/open-apis"

type FeishuRoute struct {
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

var feishuRequiredFields = map[string][]string{
	"feishu.add_approval_cc":                   []string{"instanceCode", "userIds"},
	"feishu.add_chat_members":                  []string{"chatId", "memberIdType", "memberIds"},
	"feishu.add_drive_permission":              []string{"token", "resourceType", "memberId", "memberType", "permission"},
	"feishu.add_sign_approval_task":            []string{"instanceCode", "taskId", "userIds", "addSignType"},
	"feishu.add_task_comment":                  []string{"taskGuid", "content"},
	"feishu.add_task_to_tasklist":              []string{"taskGuid", "tasklistGuid"},
	"feishu.add_wiki_member":                   []string{"spaceId", "memberId", "memberType", "memberRole"},
	"feishu.apply_drive_permission":            []string{"token", "permission"},
	"feishu.apply_minutes_permission":          []string{"minuteToken", "permission"},
	"feishu.approve_approval_task":             []string{"instanceCode", "taskId"},
	"feishu.arrange_base_dashboard":            []string{"baseToken", "dashboardId", "userIdType"},
	"feishu.batch_create_base_records":         []string{"appToken", "tableId", "records"},
	"feishu.batch_create_okrs":                 []string{"cycleId", "objectives"},
	"feishu.batch_delete_base_records":         []string{"appToken", "tableId", "recordIds"},
	"feishu.batch_get_messages":                []string{"messageIds"},
	"feishu.batch_update_base_records":         []string{"appToken", "tableId", "records"},
	"feishu.batch_update_sheet":                []string{"spreadsheetToken", "operations"},
	"feishu.cancel_approval_instance":          []string{"instanceCode"},
	"feishu.cancel_message_flag":               []string{"messageId"},
	"feishu.cancel_scheduled_send":             []string{"messageId"},
	"feishu.clear_cells":                       []string{"spreadsheetToken", "range", "clearType"},
	"feishu.complete_task":                     []string{"taskGuid"},
	"feishu.copy_base":                         []string{"appToken"},
	"feishu.copy_drive_file":                   []string{"fileToken", "type", "name", "folderToken"},
	"feishu.copy_sheet_range":                  []string{"spreadsheetToken", "sourceRange", "targetRange", "targetSheetId", "pasteType"},
	"feishu.copy_wiki_node":                    []string{"spaceId", "nodeToken"},
	"feishu.create_app_slash_command":          []string{"command", "description"},
	"feishu.create_approval_instance":          []string{"approvalCode"},
	"feishu.create_base":                       []string{"name"},
	"feishu.create_base_block":                 []string{"baseToken", "type", "name", "parentId"},
	"feishu.create_base_dashboard":             []string{"baseToken", "name", "themeStyle"},
	"feishu.create_base_dashboard_block":       []string{"baseToken", "dashboardId", "name", "type", "dataConfig", "userIdType"},
	"feishu.create_base_field":                 []string{"appToken", "tableId", "field"},
	"feishu.create_base_form":                  []string{"baseToken", "tableId", "name", "description"},
	"feishu.create_base_form_questions":        []string{"baseToken", "tableId", "formId", "questions"},
	"feishu.create_base_record":                []string{"appToken", "tableId", "fields"},
	"feishu.create_base_record_share_links":    []string{"baseToken", "tableId", "recordIds"},
	"feishu.create_base_role":                  []string{"baseToken", "role"},
	"feishu.create_base_table":                 []string{"appToken", "name"},
	"feishu.create_base_views":                 []string{"appToken", "tableId", "views"},
	"feishu.create_base_workflow":              []string{"baseToken", "workflow"},
	"feishu.create_calendar_event":             []string{"calendarId", "summary", "startTime", "endTime"},
	"feishu.create_chat":                       nil,
	"feishu.create_document":                   []string{"content"},
	"feishu.create_drive_comment":              []string{"fileToken", "fileType", "replyElements"},
	"feishu.create_drive_comment_reply":        []string{"fileToken", "fileType", "commentId", "replyElements"},
	"feishu.create_drive_folder":               []string{"name"},
	"feishu.create_drive_shortcut":             []string{"fileToken", "type", "folderToken"},
	"feishu.create_feed_shortcuts":             []string{"chatIds"},
	"feishu.create_mail_draft":                 []string{"from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	"feishu.create_mail_template":              []string{"name"},
	"feishu.create_markdown_file":              []string{"fileName", "markdown"},
	"feishu.create_message_flag":               []string{"messageId"},
	"feishu.create_okr":                        []string{"targetType", "parentId", "text"},
	"feishu.create_okr_alignment":              []string{"objectiveId", "toObjectiveId"},
	"feishu.create_okr_comment":                []string{"targetType", "targetId", "content"},
	"feishu.create_okr_progress":               []string{"targetType", "targetId", "content"},
	"feishu.create_sheet":                      []string{"spreadsheetToken", "title"},
	"feishu.create_sheet_chart":                []string{"spreadsheetToken", "properties"},
	"feishu.create_sheet_conditional_format":   []string{"spreadsheetToken", "properties"},
	"feishu.create_sheet_filter":               []string{"spreadsheetToken", "properties"},
	"feishu.create_sheet_filter_view":          []string{"spreadsheetToken", "properties"},
	"feishu.create_sheet_float_image":          []string{"spreadsheetToken", "properties"},
	"feishu.create_sheet_pivot_table":          []string{"spreadsheetToken", "properties"},
	"feishu.create_sheet_sparkline":            []string{"spreadsheetToken", "properties"},
	"feishu.create_slide":                      []string{"presentationToken", "content"},
	"feishu.create_slides_presentation":        nil,
	"feishu.create_task":                       []string{"summary"},
	"feishu.create_tasklist":                   []string{"name"},
	"feishu.create_whiteboard_diagram":         []string{"whiteboardToken", "format", "source"},
	"feishu.create_whiteboard_nodes":           []string{"whiteboardToken", "nodes"},
	"feishu.create_wiki_node":                  []string{"spaceId", "objectType"},
	"feishu.create_wiki_space":                 []string{"name"},
	"feishu.create_workbook":                   []string{"title"},
	"feishu.decline_mail_read_receipt":         []string{"messageId"},
	"feishu.delete_app_slash_command":          nil,
	"feishu.delete_base_block":                 []string{"baseToken", "blockId"},
	"feishu.delete_base_dashboard":             []string{"baseToken", "dashboardId"},
	"feishu.delete_base_dashboard_block":       []string{"baseToken", "dashboardId", "blockId"},
	"feishu.delete_base_field":                 []string{"appToken", "tableId", "fieldId"},
	"feishu.delete_base_form":                  []string{"baseToken", "tableId", "formId"},
	"feishu.delete_base_form_questions":        []string{"baseToken", "tableId", "formId", "questionIds"},
	"feishu.delete_base_record":                []string{"appToken", "tableId", "recordId"},
	"feishu.delete_base_role":                  []string{"baseToken", "roleId"},
	"feishu.delete_base_table":                 []string{"appToken", "tableId"},
	"feishu.delete_base_view":                  []string{"appToken", "tableId", "viewId"},
	"feishu.delete_calendar_event":             []string{"calendarId", "eventId"},
	"feishu.delete_document_cover":             []string{"documentId"},
	"feishu.delete_drive_comment":              []string{"fileToken", "fileType", "commentId"},
	"feishu.delete_drive_comment_reply":        []string{"fileToken", "fileType", "commentId", "replyId"},
	"feishu.delete_drive_item":                 []string{"fileToken", "type"},
	"feishu.delete_drive_version":              []string{"fileToken", "version"},
	"feishu.delete_mail_draft":                 []string{"draftId"},
	"feishu.delete_okr_alignment":              []string{"alignmentId"},
	"feishu.delete_okr_comment":                []string{"commentId"},
	"feishu.delete_okr_progress":               []string{"progressId"},
	"feishu.delete_sheet":                      []string{"spreadsheetToken"},
	"feishu.delete_sheet_chart":                []string{"spreadsheetToken", "objectId"},
	"feishu.delete_sheet_conditional_format":   []string{"spreadsheetToken", "objectId"},
	"feishu.delete_sheet_dimension":            []string{"spreadsheetToken", "range", "groupState"},
	"feishu.delete_sheet_dropdowns":            []string{"spreadsheetToken", "ranges"},
	"feishu.delete_sheet_filter":               []string{"spreadsheetToken", "objectId"},
	"feishu.delete_sheet_filter_view":          []string{"spreadsheetToken", "objectId"},
	"feishu.delete_sheet_float_image":          []string{"spreadsheetToken", "objectId"},
	"feishu.delete_sheet_pivot_table":          []string{"spreadsheetToken", "objectId"},
	"feishu.delete_sheet_sparkline":            []string{"spreadsheetToken", "objectId"},
	"feishu.delete_slide":                      []string{"presentationToken", "slideId"},
	"feishu.delete_wiki_node":                  []string{"spaceId", "nodeToken"},
	"feishu.delete_wiki_space":                 []string{"spaceId"},
	"feishu.diff_markdown_file":                []string{"fileToken"},
	"feishu.disable_base_advanced_permissions": []string{"baseToken"},
	"feishu.disable_base_workflow":             []string{"baseToken", "workflowId"},
	"feishu.download_base_attachments":         []string{"appToken", "tableId", "recordId"},
	"feishu.download_docs_media":               []string{"token"},
	"feishu.download_document_cover":           []string{"documentId"},
	"feishu.download_drive_cover":              []string{"fileToken", "spec"},
	"feishu.download_drive_export":             []string{"fileToken"},
	"feishu.download_drive_file":               []string{"fileToken"},
	"feishu.download_drive_preview":            []string{"fileToken", "previewType"},
	"feishu.download_message_resource":         []string{"messageId", "fileKey", "type"},
	"feishu.download_minutes_media":            []string{"minuteToken"},
	"feishu.download_vc_note_transcript":       []string{"noteId"},
	"feishu.enable_base_advanced_permissions":  []string{"baseToken"},
	"feishu.enable_base_workflow":              []string{"baseToken", "workflowId"},
	"feishu.export_whiteboard_svg":             []string{"whiteboardToken"},
	"feishu.fetch_document":                    []string{"documentId"},
	"feishu.fetch_markdown_file":               []string{"fileToken"},
	"feishu.fill_sheet_range":                  []string{"spreadsheetToken", "sourceRange", "targetRange", "seriesType"},
	"feishu.find_calendar_rooms":               []string{"timeSlots"},
	"feishu.forward_mail":                      []string{"messageId"},
	"feishu.freeze_sheet_dimension":            []string{"spreadsheetToken", "dimension", "count"},
	"feishu.get_approval":                      []string{"approvalCode"},
	"feishu.get_approval_instance":             []string{"instanceCode"},
	"feishu.get_base":                          []string{"appToken"},
	"feishu.get_base_dashboard":                []string{"baseToken", "dashboardId"},
	"feishu.get_base_dashboard_block":          []string{"baseToken", "dashboardId", "blockId", "userIdType"},
	"feishu.get_base_dashboard_block_data":     []string{"baseToken", "blockId"},
	"feishu.get_base_field":                    []string{"appToken", "tableId", "fieldId"},
	"feishu.get_base_form":                     []string{"baseToken", "tableId", "formId"},
	"feishu.get_base_form_detail":              []string{"shareToken"},
	"feishu.get_base_record":                   []string{"appToken", "tableId", "recordId"},
	"feishu.get_base_role":                     []string{"baseToken", "roleId"},
	"feishu.get_base_table":                    []string{"appToken", "tableId"},
	"feishu.get_base_view":                     []string{"appToken", "tableId", "viewId"},
	"feishu.get_base_view_card":                []string{"baseToken", "tableId", "viewId"},
	"feishu.get_base_view_filter":              []string{"baseToken", "tableId", "viewId"},
	"feishu.get_base_view_group":               []string{"baseToken", "tableId", "viewId"},
	"feishu.get_base_view_sort":                []string{"baseToken", "tableId", "viewId"},
	"feishu.get_base_view_timebar":             []string{"baseToken", "tableId", "viewId"},
	"feishu.get_base_view_visible_fields":      []string{"baseToken", "tableId", "viewId"},
	"feishu.get_base_workflow":                 []string{"baseToken", "workflowId", "userIdType"},
	"feishu.get_calendar_event":                []string{"calendarId", "eventId"},
	"feishu.get_calendar_meeting_info":         []string{"calendarId", "instanceIds"},
	"feishu.get_cells":                         []string{"spreadsheetToken", "ranges", "includeStyles", "renderFormulas", "skipHidden", "maxCharacters"},
	"feishu.get_chat":                          []string{"chatId"},
	"feishu.get_current_user":                  nil,
	"feishu.get_document":                      nil,
	"feishu.get_document_content":              []string{"documentId"},
	"feishu.get_document_creation":             []string{"taskId"},
	"feishu.get_document_revert_status":        []string{"documentId", "taskId"},
	"feishu.get_drive_export":                  nil,
	"feishu.get_drive_import":                  []string{"ticket"},
	"feishu.get_drive_task_status":             []string{"taskId"},
	"feishu.get_drive_version":                 []string{"fileToken", "version"},
	"feishu.get_mail_message":                  []string{"messageId"},
	"feishu.get_mail_recall_detail":            []string{"messageId"},
	"feishu.get_mail_send_status":              []string{"messageId"},
	"feishu.get_mail_signature_detail":         []string{"signatureId"},
	"feishu.get_mail_thread":                   []string{"threadId"},
	"feishu.get_minutes_detail":                []string{"minuteToken"},
	"feishu.get_minutes_download_metadata":     []string{"minuteToken"},
	"feishu.get_minutes_summary":               []string{"minuteToken"},
	"feishu.get_minutes_todos":                 []string{"minuteToken"},
	"feishu.get_minutes_transcript":            []string{"minuteToken"},
	"feishu.get_okr_comment":                   []string{"commentId"},
	"feishu.get_okr_cycle_detail":              []string{"cycleId"},
	"feishu.get_okr_progress":                  []string{"progressId"},
	"feishu.get_related_tasks":                 nil,
	"feishu.get_sheet":                         []string{"spreadsheetToken"},
	"feishu.get_sheet_changeset":               []string{"spreadsheetToken", "startRevision"},
	"feishu.get_sheet_dropdown":                []string{"spreadsheetToken", "range"},
	"feishu.get_sheet_history_revert_status":   []string{"spreadsheetToken", "transactionId"},
	"feishu.get_slide":                         []string{"presentationToken"},
	"feishu.get_slides_presentation":           []string{"presentationToken"},
	"feishu.get_slides_revert_status":          []string{"presentationToken", "taskId"},
	"feishu.get_slides_screenshots":            []string{"presentationToken"},
	"feishu.get_task":                          []string{"taskGuid"},
	"feishu.get_typed_table":                   []string{"spreadsheetToken", "range", "noHeader"},
	"feishu.get_user":                          nil,
	"feishu.get_vc_meeting":                    []string{"meetingId"},
	"feishu.get_vc_meeting_note":               []string{"meetingId"},
	"feishu.get_vc_note":                       []string{"noteId"},
	"feishu.get_vc_recording_metadata":         []string{"meetingId"},
	"feishu.get_wiki_node":                     []string{"token"},
	"feishu.get_wiki_space":                    []string{"spaceId"},
	"feishu.get_wiki_task":                     []string{"taskId"},
	"feishu.get_workbook":                      []string{"spreadsheetToken"},
	"feishu.group_sheet_dimension":             []string{"spreadsheetToken", "range", "groupState"},
	"feishu.hide_sheet_dimension":              []string{"spreadsheetToken", "range", "groupState"},
	"feishu.insert_docs_media":                 []string{"documentId", "fileUrl", "type"},
	"feishu.insert_sheet_dimension":            []string{"spreadsheetToken", "position", "count", "inheritStyle"},
	"feishu.inspect_drive_item":                []string{"token", "type"},
	"feishu.list_active_vc_meetings":           nil,
	"feishu.list_app_slash_commands":           nil,
	"feishu.list_approval_tasks":               []string{"topic"},
	"feishu.list_base_blocks":                  []string{"baseToken", "parentId", "type"},
	"feishu.list_base_dashboard_blocks":        []string{"baseToken", "dashboardId", "pageSize", "pageToken"},
	"feishu.list_base_dashboards":              []string{"baseToken", "pageSize", "pageToken"},
	"feishu.list_base_fields":                  []string{"appToken", "tableId"},
	"feishu.list_base_form_questions":          []string{"baseToken", "tableId", "formId"},
	"feishu.list_base_forms":                   []string{"baseToken", "tableId", "pageSize", "pageToken"},
	"feishu.list_base_record_history":          []string{"baseToken", "tableId", "recordId", "maxVersion", "pageSize"},
	"feishu.list_base_records":                 []string{"appToken", "tableId"},
	"feishu.list_base_roles":                   []string{"baseToken"},
	"feishu.list_base_tables":                  []string{"appToken"},
	"feishu.list_base_views":                   []string{"appToken", "tableId"},
	"feishu.list_base_workflows":               []string{"baseToken", "status", "pageSize"},
	"feishu.list_bitable_fields":               []string{"appToken", "tableId"},
	"feishu.list_bitable_tables":               []string{"appToken"},
	"feishu.list_calendar_agenda":              []string{"calendarId", "startTime", "endTime"},
	"feishu.list_chat_members":                 []string{"chatId"},
	"feishu.list_chats":                        nil,
	"feishu.list_department_users":             []string{"departmentId"},
	"feishu.list_departments":                  nil,
	"feishu.list_document_blocks":              []string{"documentId"},
	"feishu.list_document_history":             []string{"documentId"},
	"feishu.list_drive_comments":               []string{"fileToken", "fileType"},
	"feishu.list_drive_files":                  nil,
	"feishu.list_drive_permissions":            []string{"token", "resourceType"},
	"feishu.list_drive_previews":               []string{"fileToken"},
	"feishu.list_drive_secure_labels":          nil,
	"feishu.list_drive_versions":               []string{"fileToken"},
	"feishu.list_feed_group_items":             []string{"feedGroupId"},
	"feishu.list_feed_groups":                  nil,
	"feishu.list_feed_shortcuts":               nil,
	"feishu.list_initiated_approval_instances": nil,
	"feishu.list_mail_messages":                nil,
	"feishu.list_mail_signatures":              nil,
	"feishu.list_message_flags":                nil,
	"feishu.list_messages":                     []string{"containerIdType", "containerId"},
	"feishu.list_okr_alignments":               []string{"objectiveId"},
	"feishu.list_okr_categories":               nil,
	"feishu.list_okr_comments":                 []string{"targetType", "targetId"},
	"feishu.list_okr_cycles":                   nil,
	"feishu.list_okr_progress":                 []string{"targetType", "targetId"},
	"feishu.list_sheet_charts":                 []string{"spreadsheetToken", "objectId"},
	"feishu.list_sheet_conditional_formats":    []string{"spreadsheetToken", "objectId"},
	"feishu.list_sheet_filter_views":           []string{"spreadsheetToken", "objectId"},
	"feishu.list_sheet_filters":                []string{"spreadsheetToken"},
	"feishu.list_sheet_float_images":           []string{"spreadsheetToken", "objectId"},
	"feishu.list_sheet_history":                []string{"spreadsheetToken"},
	"feishu.list_sheet_pivot_tables":           []string{"spreadsheetToken", "objectId"},
	"feishu.list_sheet_sparklines":             []string{"spreadsheetToken", "objectId"},
	"feishu.list_slides_history":               []string{"presentationToken"},
	"feishu.list_tasks":                        nil,
	"feishu.list_thread_messages":              []string{"threadId"},
	"feishu.list_vc_meeting_events":            []string{"meetingId"},
	"feishu.list_whiteboard_nodes":             []string{"whiteboardToken"},
	"feishu.list_wiki_members":                 []string{"spaceId"},
	"feishu.list_wiki_nodes":                   []string{"spaceId"},
	"feishu.list_wiki_spaces":                  nil,
	"feishu.manage_minutes_todos":              []string{"minuteToken", "todos"},
	"feishu.manage_task_assignees":             []string{"taskGuid", "operation", "assigneeIds"},
	"feishu.manage_task_followers":             []string{"taskGuid", "operation", "followerIds"},
	"feishu.manage_task_reminders":             []string{"taskGuid", "operation"},
	"feishu.manage_tasklist_members":           []string{"tasklistGuid", "operation", "members"},
	"feishu.merge_sheet_range":                 []string{"spreadsheetToken", "range", "mergeType"},
	"feishu.modify_mail_messages":              []string{"messageIds"},
	"feishu.move_base_block":                   []string{"baseToken", "blockId", "parentId", "beforeId", "afterId"},
	"feishu.move_drive_item":                   []string{"fileToken", "type", "folderToken"},
	"feishu.move_sheet_dimension":              []string{"spreadsheetToken", "sheetId", "sourceRange", "target"},
	"feishu.move_sheet_range":                  []string{"spreadsheetToken", "sourceRange", "targetRange", "targetSheetId", "pasteType"},
	"feishu.move_wiki_node":                    []string{"spaceId", "nodeToken", "targetSpaceId"},
	"feishu.overwrite_markdown_file":           []string{"fileToken", "markdown"},
	"feishu.patch_markdown_file":               []string{"fileToken", "pattern", "replacement"},
	"feishu.patch_okr":                         []string{"targetType", "targetId"},
	"feishu.preview_docs_media":                []string{"token"},
	"feishu.put_typed_table":                   []string{"spreadsheetToken", "table"},
	"feishu.query_base_data":                   []string{"appToken", "dsl"},
	"feishu.query_calendar_freebusy":           []string{"userId", "startTime", "endTime"},
	"feishu.query_feed_group_items":            []string{"feedGroupId", "feedIds"},
	"feishu.query_my_attendance_tasks":         []string{"checkDateFrom", "checkDateTo"},
	"feishu.recall_sent_mail":                  []string{"messageId"},
	"feishu.reject_approval_task":              []string{"instanceCode", "taskId"},
	"feishu.remind_approval_tasks":             []string{"instanceCode", "taskIds"},
	"feishu.remove_base_attachments":           []string{"appToken", "tableId", "recordId", "fieldId", "fileTokens"},
	"feishu.remove_chat_members":               []string{"chatId", "memberIdType", "memberIds"},
	"feishu.remove_drive_permission":           []string{"token", "resourceType", "memberId", "memberType"},
	"feishu.remove_feed_shortcuts":             []string{"chatIds"},
	"feishu.remove_wiki_member":                []string{"spaceId", "memberId", "memberType", "memberRole"},
	"feishu.rename_base_block":                 []string{"baseToken", "blockId", "name"},
	"feishu.rename_base_view":                  []string{"baseToken", "tableId", "viewId", "name"},
	"feishu.render_slide_screenshot":           []string{"content"},
	"feishu.reopen_okr_comment":                []string{"commentId"},
	"feishu.reopen_task":                       []string{"taskGuid"},
	"feishu.reorder_okrs":                      []string{"targetType", "parentId", "orderedIds"},
	"feishu.replace_cells":                     []string{"spreadsheetToken", "searchTerm", "replacement", "range", "options"},
	"feishu.replace_minutes_speaker":           []string{"minuteToken", "toUserId"},
	"feishu.replace_minutes_summary":           []string{"minuteToken", "summary"},
	"feishu.replace_minutes_words":             []string{"minuteToken", "replacements"},
	"feishu.replace_slide_elements":            []string{"presentationToken", "slideId", "parts"},
	"feishu.replace_slides":                    []string{"presentationToken", "pages"},
	"feishu.reply_all_mail":                    []string{"messageId"},
	"feishu.reply_calendar_event":              []string{"calendarId", "eventId", "status"},
	"feishu.reply_mail":                        []string{"messageId"},
	"feishu.reply_message":                     []string{"messageId", "msgType", "content"},
	"feishu.resize_sheet_range":                []string{"spreadsheetToken", "dimension", "range", "type", "pixels"},
	"feishu.revert_document":                   []string{"documentId", "historyVersionId"},
	"feishu.revert_drive_version":              []string{"fileToken", "version"},
	"feishu.revert_sheet_history":              []string{"spreadsheetToken", "historyVersionId"},
	"feishu.revert_slides_history":             []string{"presentationToken", "historyVersionId"},
	"feishu.rollback_approval_task":            []string{"instanceCode", "taskId", "nodeIds"},
	"feishu.search_approvals":                  nil,
	"feishu.search_base_field_options":         []string{"appToken", "tableId", "fieldId"},
	"feishu.search_base_records":               []string{"appToken", "tableId", "keyword", "searchFields"},
	"feishu.search_bitable_records":            []string{"appToken", "tableId"},
	"feishu.search_calendar_events":            []string{"calendarId"},
	"feishu.search_cells":                      []string{"spreadsheetToken", "searchTerm", "range", "options", "offset", "maxMatches"},
	"feishu.search_chats":                      []string{"query"},
	"feishu.search_documents":                  nil,
	"feishu.search_drive_items":                nil,
	"feishu.search_mail_messages":              nil,
	"feishu.search_messages":                   nil,
	"feishu.search_minutes":                    nil,
	"feishu.search_tasklists":                  nil,
	"feishu.search_tasks":                      nil,
	"feishu.search_users":                      nil,
	"feishu.search_vc_meetings":                nil,
	"feishu.send_mail":                         []string{"from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	"feishu.send_mail_draft":                   []string{"draftId"},
	"feishu.send_mail_read_receipt":            []string{"messageId"},
	"feishu.send_rich_message":                 []string{"receiveId", "contentKind"},
	"feishu.send_vc_meeting_message":           []string{"meetingId", "messageType", "content"},
	"feishu.set_base_view_card":                []string{"baseToken", "tableId", "viewId", "config"},
	"feishu.set_base_view_filter":              []string{"baseToken", "tableId", "viewId", "config"},
	"feishu.set_base_view_group":               []string{"baseToken", "tableId", "viewId", "config"},
	"feishu.set_base_view_sort":                []string{"baseToken", "tableId", "viewId", "config"},
	"feishu.set_base_view_timebar":             []string{"baseToken", "tableId", "viewId", "config"},
	"feishu.set_base_view_visible_fields":      []string{"baseToken", "tableId", "viewId", "config"},
	"feishu.set_cells":                         []string{"spreadsheetToken", "range", "cells", "allowOverwrite", "copyToRange"},
	"feishu.set_sheet_cell_image":              []string{"spreadsheetToken", "range", "imageUrl"},
	"feishu.set_sheet_dropdown":                []string{"spreadsheetToken", "range", "options", "sourceRange", "colors", "multiple", "highlight"},
	"feishu.set_task_ancestor":                 []string{"taskGuid"},
	"feishu.share_mail_to_chat":                []string{"receiveId"},
	"feishu.solve_okr_comment":                 []string{"commentId"},
	"feishu.sort_sheet_range":                  []string{"spreadsheetToken", "range", "sortConditions", "hasHeader"},
	"feishu.submit_base_form":                  []string{"shareToken", "content"},
	"feishu.submit_drive_export":               []string{"token", "type", "fileExtension"},
	"feishu.submit_drive_import":               []string{"fileUrl", "type"},
	"feishu.submit_wiki_move_to_drive":         []string{"nodeToken"},
	"feishu.subscribe_mail_events":             nil,
	"feishu.suggest_calendar_times":            []string{"timeRanges", "durationMinutes"},
	"feishu.transfer_approval_task":            []string{"instanceCode", "taskId", "transferUserId"},
	"feishu.trash_mail_messages":               []string{"messageIds"},
	"feishu.triage_mail_messages":              nil,
	"feishu.ungroup_sheet_dimension":           []string{"spreadsheetToken", "range", "groupState"},
	"feishu.unhide_sheet_dimension":            []string{"spreadsheetToken", "range", "groupState"},
	"feishu.unmerge_sheet_range":               []string{"spreadsheetToken", "range", "mergeType"},
	"feishu.unsubscribe_mail_events":           nil,
	"feishu.update_app_slash_command":          nil,
	"feishu.update_base_dashboard":             []string{"baseToken", "dashboardId", "name", "themeStyle"},
	"feishu.update_base_dashboard_block":       []string{"baseToken", "dashboardId", "blockId", "name", "dataConfig", "userIdType"},
	"feishu.update_base_field":                 []string{"appToken", "tableId", "fieldId", "field"},
	"feishu.update_base_form":                  []string{"baseToken", "tableId", "formId", "name", "description"},
	"feishu.update_base_form_questions":        []string{"baseToken", "tableId", "formId", "questions"},
	"feishu.update_base_record":                []string{"appToken", "tableId", "recordId", "fields"},
	"feishu.update_base_role":                  []string{"baseToken", "roleId", "changes"},
	"feishu.update_base_table":                 []string{"appToken", "tableId", "name"},
	"feishu.update_base_workflow":              []string{"baseToken", "workflowId", "workflow"},
	"feishu.update_calendar_event":             []string{"calendarId", "eventId"},
	"feishu.update_chat":                       []string{"chatId"},
	"feishu.update_document":                   []string{"documentId", "command"},
	"feishu.update_document_cover":             []string{"documentId", "fileUrl"},
	"feishu.update_drive_comment":              []string{"fileToken", "fileType", "commentId", "solved"},
	"feishu.update_drive_permission":           []string{"token", "resourceType", "memberId", "memberType", "permission"},
	"feishu.update_drive_secure_label":         []string{"token", "labelId"},
	"feishu.update_mail_draft":                 []string{"draftId", "from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	"feishu.update_mail_template":              []string{"templateId"},
	"feishu.update_minutes_title":              []string{"minuteToken", "topic"},
	"feishu.update_okr_comment":                []string{"commentId", "content"},
	"feishu.update_okr_indicator":              []string{"targetType", "targetId", "currentValue"},
	"feishu.update_okr_progress":               []string{"progressId"},
	"feishu.update_okr_weights":                []string{"targetType", "parentId", "weights"},
	"feishu.update_sheet":                      []string{"spreadsheetToken"},
	"feishu.update_sheet_chart":                []string{"spreadsheetToken", "objectId", "properties"},
	"feishu.update_sheet_conditional_format":   []string{"spreadsheetToken", "objectId", "properties"},
	"feishu.update_sheet_dropdowns":            []string{"spreadsheetToken", "ranges", "validation"},
	"feishu.update_sheet_filter":               []string{"spreadsheetToken", "objectId", "properties"},
	"feishu.update_sheet_filter_view":          []string{"spreadsheetToken", "objectId", "properties"},
	"feishu.update_sheet_float_image":          []string{"spreadsheetToken", "objectId", "properties"},
	"feishu.update_sheet_pivot_table":          []string{"spreadsheetToken", "objectId", "properties"},
	"feishu.update_sheet_sparkline":            []string{"spreadsheetToken", "objectId", "properties"},
	"feishu.update_task":                       []string{"taskGuid"},
	"feishu.upload_base_attachments":           []string{"appToken", "tableId", "recordId", "fieldId", "files"},
	"feishu.upload_docs_media":                 []string{"fileUrl", "parentType", "parentNode"},
	"feishu.upload_drive_file":                 []string{"fileUrl"},
	"feishu.upload_minutes_media":              []string{"fileUrl"},
	"feishu.upload_okr_image":                  []string{"targetId", "targetType", "fileUrl"},
	"feishu.upload_slides_media":               []string{"presentationToken", "fileUrl"},
	"feishu.upload_task_attachment":            []string{"resourceId", "fileUrl"},
	"feishu.upsert_base_record":                []string{"appToken", "tableId", "fields"},
	"feishu.verify_sheet_formulas":             []string{"spreadsheetToken"},
}

var feishuRoutes = map[string]FeishuRoute{
	"feishu.add_approval_cc": {
		Method: "POST",
		Path:   "/feishu/add_approval_cc",
		Body:   []string{"instanceCode", "userIds", "comment", "userIdType"},
	},
	"feishu.add_chat_members": {
		Method: "POST",
		Path:   "/feishu/add_chat_members",
		Body:   []string{"chatId", "memberIdType", "memberIds"},
	},
	"feishu.add_drive_permission": {
		Method: "POST",
		Path:   "/feishu/add_drive_permission",
		Body:   []string{"token", "resourceType", "memberId", "memberType", "permission", "permType", "memberKind", "needNotification"},
	},
	"feishu.add_sign_approval_task": {
		Method: "POST",
		Path:   "/feishu/add_sign_approval_task",
		Body:   []string{"instanceCode", "taskId", "userIds", "addSignType", "approvalMethod", "comment", "userIdType"},
	},
	"feishu.add_task_comment": {
		Method: "POST",
		Path:   "/task/v2/comments",
		Body:   []string{"taskGuid", "content", "userIdType"},
	},
	"feishu.add_task_to_tasklist": {
		Method: "POST",
		Path:   "/task/v2/tasks/add_tasklist",
		Body:   []string{"taskGuid", "tasklistGuid", "userIdType"},
	},
	"feishu.add_wiki_member": {
		Method: "POST",
		Path:   "/wiki/v2/spaces/members",
		Body:   []string{"spaceId", "memberId", "memberType", "memberRole", "notify"},
	},
	"feishu.apply_drive_permission": {
		Method: "POST",
		Path:   "/feishu/apply_drive_permission",
		Body:   []string{"token", "type", "permission", "remark"},
	},
	"feishu.apply_minutes_permission": {
		Method: "POST",
		Path:   "/feishu/apply_minutes_permission",
		Body:   []string{"minuteToken", "permission"},
	},
	"feishu.approve_approval_task": {
		Method: "POST",
		Path:   "/feishu/approve_approval_task",
		Body:   []string{"instanceCode", "taskId", "form", "comment"},
	},
	"feishu.arrange_base_dashboard": {
		Method: "POST",
		Path:   "/feishu/arrange_base_dashboard",
		Body:   []string{"baseToken", "dashboardId", "userIdType"},
	},
	"feishu.batch_create_base_records": {
		Method: "POST",
		Path:   "/feishu/batch_create_base_records",
		Body:   []string{"appToken", "tableId", "records", "userIdType"},
	},
	"feishu.batch_create_okrs": {
		Method: "POST",
		Path:   "/feishu/batch_create_okrs",
		Body:   []string{"cycleId", "objectives", "rollbackOnFailure", "userIdType"},
	},
	"feishu.batch_delete_base_records": {
		Method: "POST",
		Path:   "/feishu/batch_delete_base_records",
		Body:   []string{"appToken", "tableId", "recordIds"},
	},
	"feishu.batch_get_messages": {
		Method: "GET",
		Path:   "/feishu/batch_get_messages",
		Query:  []string{"messageIds"},
	},
	"feishu.batch_update_base_records": {
		Method: "POST",
		Path:   "/feishu/batch_update_base_records",
		Body:   []string{"appToken", "tableId", "records", "userIdType"},
	},
	"feishu.batch_update_sheet": {
		Method: "POST",
		Path:   "/feishu/batch_update_sheet",
		Body:   []string{"spreadsheetToken", "operations", "continueOnError"},
	},
	"feishu.cancel_approval_instance": {
		Method: "POST",
		Path:   "/feishu/cancel_approval_instance",
		Body:   []string{"instanceCode"},
	},
	"feishu.cancel_message_flag": {
		Method: "POST",
		Path:   "/feishu/cancel_message_flag",
		Body:   []string{"messageId", "itemType", "flagType"},
	},
	"feishu.cancel_scheduled_send": {
		Method: "POST",
		Path:   "/feishu/cancel_scheduled_send",
		Body:   []string{"mailboxId", "messageId"},
	},
	"feishu.clear_cells": {
		Method: "POST",
		Path:   "/feishu/clear_cells",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "clearType"},
	},
	"feishu.complete_task": {
		Method: "PATCH",
		Path:   "/task/v2/tasks",
		Body:   []string{"taskGuid", "userIdType"},
	},
	"feishu.copy_base": {
		Method: "POST",
		Path:   "/feishu/copy_base",
		Body:   []string{"appToken", "name", "folderToken", "withoutContent", "timeZone"},
	},
	"feishu.copy_drive_file": {
		Method: "POST",
		Path:   "/drive/v1/files/{fileToken}/copy",
		PathMap: map[string]string{
			"{fileToken}": "fileToken",
		},
		Body: []string{"type", "name", "folderToken", "userIdType"},
	},
	"feishu.copy_sheet_range": {
		Method: "POST",
		Path:   "/feishu/copy_sheet_range",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "sourceRange", "targetRange", "targetSheetId", "pasteType"},
	},
	"feishu.copy_wiki_node": {
		Method: "POST",
		Path:   "/wiki/v2/spaces/nodes/copy",
		Body:   []string{"spaceId", "nodeToken", "targetSpaceId", "targetParentToken", "title"},
	},
	"feishu.create_app_slash_command": {
		Method: "POST",
		Path:   "/application/v7/app_slash_commands",
		Body:   []string{"command", "description", "descriptionI18n", "iconKey", "force"},
	},
	"feishu.create_approval_instance": {
		Method: "POST",
		Path:   "/feishu/create_approval_instance",
		Body:   []string{"approvalCode", "form", "nodeApprovers", "nodeCcUsers", "idempotencyKey"},
	},
	"feishu.create_base": {
		Method: "POST",
		Path:   "/feishu/create_base",
		Body:   []string{"name", "folderToken", "timeZone", "initialTable"},
	},
	"feishu.create_base_block": {
		Method: "POST",
		Path:   "/feishu/create_base_block",
		Body:   []string{"baseToken", "type", "name", "parentId"},
	},
	"feishu.create_base_dashboard": {
		Method: "POST",
		Path:   "/feishu/create_base_dashboard",
		Body:   []string{"baseToken", "name", "themeStyle"},
	},
	"feishu.create_base_dashboard_block": {
		Method: "POST",
		Path:   "/feishu/create_base_dashboard_block",
		Body:   []string{"baseToken", "dashboardId", "name", "type", "dataConfig", "userIdType"},
	},
	"feishu.create_base_field": {
		Method: "POST",
		Path:   "/feishu/create_base_field",
		Body:   []string{"appToken", "tableId", "field"},
	},
	"feishu.create_base_form": {
		Method: "POST",
		Path:   "/feishu/create_base_form",
		Body:   []string{"baseToken", "tableId", "name", "description"},
	},
	"feishu.create_base_form_questions": {
		Method: "POST",
		Path:   "/feishu/create_base_form_questions",
		Body:   []string{"baseToken", "tableId", "formId", "questions"},
	},
	"feishu.create_base_record": {
		Method: "POST",
		Path:   "/feishu/create_base_record",
		Body:   []string{"appToken", "tableId", "fields", "userIdType"},
	},
	"feishu.create_base_record_share_links": {
		Method: "POST",
		Path:   "/feishu/create_base_record_share_links",
		Body:   []string{"baseToken", "tableId", "recordIds"},
	},
	"feishu.create_base_role": {
		Method: "POST",
		Path:   "/feishu/create_base_role",
		Body:   []string{"baseToken", "role"},
	},
	"feishu.create_base_table": {
		Method: "POST",
		Path:   "/feishu/create_base_table",
		Body:   []string{"appToken", "name", "fields"},
	},
	"feishu.create_base_views": {
		Method: "POST",
		Path:   "/feishu/create_base_views",
		Body:   []string{"appToken", "tableId", "views"},
	},
	"feishu.create_base_workflow": {
		Method: "POST",
		Path:   "/feishu/create_base_workflow",
		Body:   []string{"baseToken", "workflow"},
	},
	"feishu.create_calendar_event": {
		Method: "POST",
		Path:   "/calendar/v4/calendars/events",
		Body:   []string{"calendarId", "summary", "description", "startTime", "endTime", "timezone", "isAllDay", "visibility", "attendeeAbility", "freeBusyStatus", "location", "recurrence", "reminders", "attendees", "notifyAttendees"},
	},
	"feishu.create_chat": {
		Method: "POST",
		Path:   "/feishu/create_chat",
		Body:   []string{"name", "description", "ownerId", "userIdType", "userIds", "botIds", "chatMode", "chatType", "external"},
	},
	"feishu.create_document": {
		Method: "POST",
		Path:   "/docs_ai/v1/documents",
		Body:   []string{"content", "title", "format", "parentToken", "parentPosition", "referenceMap"},
	},
	"feishu.create_drive_comment": {
		Method: "POST",
		Path:   "/drive/v1/files/{fileToken}/new_comments",
		PathMap: map[string]string{
			"{fileToken}": "fileToken",
		},
		Body: []string{"fileType", "replyElements", "anchor"},
	},
	"feishu.create_drive_comment_reply": {
		Method: "POST",
		Path:   "/replies",
		Body:   []string{"fileToken", "fileType", "commentId", "replyElements"},
	},
	"feishu.create_drive_folder": {
		Method: "POST",
		Path:   "/drive/v1/files/create_folder",
		Body:   []string{"name", "folderToken"},
	},
	"feishu.create_drive_shortcut": {
		Method: "POST",
		Path:   "/feishu/create_drive_shortcut",
		Body:   []string{"fileToken", "type", "folderToken"},
	},
	"feishu.create_feed_shortcuts": {
		Method: "POST",
		Path:   "/feishu/create_feed_shortcuts",
		Body:   []string{"chatIds", "position"},
	},
	"feishu.create_mail_draft": {
		Method: "POST",
		Path:   "/feishu/create_mail_draft",
		Body:   []string{"mailboxId", "from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	},
	"feishu.create_mail_template": {
		Method: "POST",
		Path:   "/feishu/create_mail_template",
		Body:   []string{"mailboxId", "name", "subject", "templateContent", "isPlainText", "to", "cc", "bcc", "attachments"},
	},
	"feishu.create_markdown_file": {
		Method: "POST",
		Path:   "/feishu/create_markdown_file",
		Body:   []string{"fileName", "markdown", "folderToken", "wikiToken"},
	},
	"feishu.create_message_flag": {
		Method: "POST",
		Path:   "/feishu/create_message_flag",
		Body:   []string{"messageId", "itemType", "flagType"},
	},
	"feishu.create_okr": {
		Method: "POST",
		Path:   "/feishu/create_okr",
		Body:   []string{"targetType", "parentId", "text", "mentions", "notes", "notesMentions", "categoryId", "userIdType"},
	},
	"feishu.create_okr_alignment": {
		Method: "POST",
		Path:   "/feishu/create_okr_alignment",
		Body:   []string{"objectiveId", "toObjectiveId"},
	},
	"feishu.create_okr_comment": {
		Method: "POST",
		Path:   "/feishu/create_okr_comment",
		Body:   []string{"targetType", "targetId", "content", "selectedText", "refCommentId", "userIdType"},
	},
	"feishu.create_okr_progress": {
		Method: "POST",
		Path:   "/feishu/create_okr_progress",
		Body:   []string{"targetType", "targetId", "content", "percent", "status", "sourceTitle", "sourceUrl", "userIdType"},
	},
	"feishu.create_sheet": {
		Method: "POST",
		Path:   "/feishu/create_sheet",
		Body:   []string{"spreadsheetToken", "title", "index", "rowCount", "columnCount"},
	},
	"feishu.create_sheet_chart": {
		Method: "POST",
		Path:   "/feishu/create_sheet_chart",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "properties"},
	},
	"feishu.create_sheet_conditional_format": {
		Method: "POST",
		Path:   "/feishu/create_sheet_conditional_format",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "properties"},
	},
	"feishu.create_sheet_filter": {
		Method: "POST",
		Path:   "/feishu/create_sheet_filter",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "properties"},
	},
	"feishu.create_sheet_filter_view": {
		Method: "POST",
		Path:   "/feishu/create_sheet_filter_view",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "properties"},
	},
	"feishu.create_sheet_float_image": {
		Method: "POST",
		Path:   "/feishu/create_sheet_float_image",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "properties"},
	},
	"feishu.create_sheet_pivot_table": {
		Method: "POST",
		Path:   "/feishu/create_sheet_pivot_table",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "properties"},
	},
	"feishu.create_sheet_sparkline": {
		Method: "POST",
		Path:   "/feishu/create_sheet_sparkline",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "properties"},
	},
	"feishu.create_slide": {
		Method: "POST",
		Path:   "/slides_ai/v1/xml_presentations/slide",
		Body:   []string{"presentationToken", "presentationType", "content", "beforeSlideId", "revisionId"},
	},
	"feishu.create_slides_presentation": {
		Method: "POST",
		Path:   "/slides_ai/v1/xml_presentations",
		Body:   []string{"title", "slides"},
	},
	"feishu.create_task": {
		Method: "POST",
		Path:   "/task/v2/tasks",
		Body:   []string{"summary", "description", "start", "due", "members", "tasklistGuids", "reminderOffsetsMinutes", "clientToken", "userIdType"},
	},
	"feishu.create_tasklist": {
		Method: "POST",
		Path:   "/task/v2/tasklists",
		Body:   []string{"name", "members", "userIdType"},
	},
	"feishu.create_whiteboard_diagram": {
		Method: "POST",
		Path:   "/board/v1/whiteboards/{whiteboardToken}/nodes/plantuml",
		PathMap: map[string]string{
			"{whiteboardToken}": "whiteboardToken",
		},
		Body: []string{"format", "source", "overwrite", "idempotentToken"},
	},
	"feishu.create_whiteboard_nodes": {
		Method: "POST",
		Path:   "/board/v1/whiteboards/{whiteboardToken}/nodes",
		PathMap: map[string]string{
			"{whiteboardToken}": "whiteboardToken",
		},
		Body: []string{"nodes", "overwrite", "idempotentToken"},
	},
	"feishu.create_wiki_node": {
		Method: "POST",
		Path:   "/wiki/v2/spaces/nodes",
		Body:   []string{"spaceId", "objectType", "parentNodeToken", "nodeType", "title", "originNodeToken"},
	},
	"feishu.create_wiki_space": {
		Method: "POST",
		Path:   "/wiki/v2/spaces",
		Body:   []string{"name", "description"},
	},
	"feishu.create_workbook": {
		Method: "POST",
		Path:   "/feishu/create_workbook",
		Body:   []string{"title", "folderToken"},
	},
	"feishu.decline_mail_read_receipt": {
		Method: "POST",
		Path:   "/feishu/decline_mail_read_receipt",
		Body:   []string{"mailboxId", "messageId"},
	},
	"feishu.delete_app_slash_command": {
		Method: "DELETE",
		Path:   "/application/v7/app_slash_commands",
		Body:   []string{"commandId", "command"},
	},
	"feishu.delete_base_block": {
		Method: "POST",
		Path:   "/feishu/delete_base_block",
		Body:   []string{"baseToken", "blockId"},
	},
	"feishu.delete_base_dashboard": {
		Method: "POST",
		Path:   "/feishu/delete_base_dashboard",
		Body:   []string{"baseToken", "dashboardId"},
	},
	"feishu.delete_base_dashboard_block": {
		Method: "POST",
		Path:   "/feishu/delete_base_dashboard_block",
		Body:   []string{"baseToken", "dashboardId", "blockId"},
	},
	"feishu.delete_base_field": {
		Method: "POST",
		Path:   "/feishu/delete_base_field",
		Body:   []string{"appToken", "tableId", "fieldId"},
	},
	"feishu.delete_base_form": {
		Method: "POST",
		Path:   "/feishu/delete_base_form",
		Body:   []string{"baseToken", "tableId", "formId"},
	},
	"feishu.delete_base_form_questions": {
		Method: "POST",
		Path:   "/feishu/delete_base_form_questions",
		Body:   []string{"baseToken", "tableId", "formId", "questionIds"},
	},
	"feishu.delete_base_record": {
		Method: "POST",
		Path:   "/feishu/delete_base_record",
		Body:   []string{"appToken", "tableId", "recordId"},
	},
	"feishu.delete_base_role": {
		Method: "POST",
		Path:   "/feishu/delete_base_role",
		Body:   []string{"baseToken", "roleId"},
	},
	"feishu.delete_base_table": {
		Method: "POST",
		Path:   "/feishu/delete_base_table",
		Body:   []string{"appToken", "tableId"},
	},
	"feishu.delete_base_view": {
		Method: "POST",
		Path:   "/feishu/delete_base_view",
		Body:   []string{"appToken", "tableId", "viewId"},
	},
	"feishu.delete_calendar_event": {
		Method: "DELETE",
		Path:   "/calendar/v4/calendars/events",
		Body:   []string{"calendarId", "eventId", "notifyAttendees"},
	},
	"feishu.delete_document_cover": {
		Method: "POST",
		Path:   "/feishu/delete_document_cover",
		Body:   []string{"documentId"},
	},
	"feishu.delete_drive_comment": {
		Method: "POST",
		Path:   "/feishu/delete_drive_comment",
		Body:   []string{"fileToken", "fileType", "commentId"},
	},
	"feishu.delete_drive_comment_reply": {
		Method: "DELETE",
		Path:   "/replies/{replyId}",
		PathMap: map[string]string{
			"{replyId}": "replyId",
		},
		Body: []string{"fileToken", "fileType", "commentId"},
	},
	"feishu.delete_drive_item": {
		Method: "DELETE",
		Path:   "/drive/v1/files/{fileToken}",
		PathMap: map[string]string{
			"{fileToken}": "fileToken",
		},
		Body: []string{"type"},
	},
	"feishu.delete_drive_version": {
		Method: "POST",
		Path:   "/feishu/delete_drive_version",
		Body:   []string{"fileToken", "version"},
	},
	"feishu.delete_mail_draft": {
		Method: "POST",
		Path:   "/feishu/delete_mail_draft",
		Body:   []string{"mailboxId", "draftId"},
	},
	"feishu.delete_okr_alignment": {
		Method: "POST",
		Path:   "/feishu/delete_okr_alignment",
		Body:   []string{"alignmentId"},
	},
	"feishu.delete_okr_comment": {
		Method: "POST",
		Path:   "/feishu/delete_okr_comment",
		Body:   []string{"commentId"},
	},
	"feishu.delete_okr_progress": {
		Method: "POST",
		Path:   "/feishu/delete_okr_progress",
		Body:   []string{"progressId"},
	},
	"feishu.delete_sheet": {
		Method: "POST",
		Path:   "/feishu/delete_sheet",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName"},
	},
	"feishu.delete_sheet_chart": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_chart",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.delete_sheet_conditional_format": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_conditional_format",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.delete_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "groupState"},
	},
	"feishu.delete_sheet_dropdowns": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_dropdowns",
		Body:   []string{"spreadsheetToken", "ranges"},
	},
	"feishu.delete_sheet_filter": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_filter",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.delete_sheet_filter_view": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_filter_view",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.delete_sheet_float_image": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_float_image",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.delete_sheet_pivot_table": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_pivot_table",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.delete_sheet_sparkline": {
		Method: "POST",
		Path:   "/feishu/delete_sheet_sparkline",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.delete_slide": {
		Method: "DELETE",
		Path:   "/slides_ai/v1/xml_presentations/slide",
		Body:   []string{"presentationToken", "presentationType", "slideId", "revisionId"},
	},
	"feishu.delete_wiki_node": {
		Method: "DELETE",
		Path:   "/wiki/v2/spaces/nodes",
		Body:   []string{"spaceId", "nodeToken", "objectType", "includeChildren"},
	},
	"feishu.delete_wiki_space": {
		Method: "DELETE",
		Path:   "/wiki/v2/spaces",
		Body:   []string{"spaceId"},
	},
	"feishu.diff_markdown_file": {
		Method: "GET",
		Path:   "/feishu/diff_markdown_file",
		Query:  []string{"fileToken", "fromVersion", "toVersion", "markdown", "contextLines"},
	},
	"feishu.disable_base_advanced_permissions": {
		Method: "POST",
		Path:   "/feishu/disable_base_advanced_permissions",
		Body:   []string{"baseToken"},
	},
	"feishu.disable_base_workflow": {
		Method: "POST",
		Path:   "/feishu/disable_base_workflow",
		Body:   []string{"baseToken", "workflowId"},
	},
	"feishu.download_base_attachments": {
		Method: "POST",
		Path:   "/get_attachments",
		Body:   []string{"appToken", "tableId", "recordId", "fileTokens"},
	},
	"feishu.download_docs_media": {
		Method: "GET",
		Path:   "/feishu/download_docs_media",
		Query:  []string{"token", "type", "fileName"},
	},
	"feishu.download_document_cover": {
		Method: "GET",
		Path:   "/feishu/download_document_cover",
		Query:  []string{"documentId", "fileName"},
	},
	"feishu.download_drive_cover": {
		Method: "GET",
		Path:   "/feishu/download_drive_cover",
		Query:  []string{"fileToken", "spec", "version", "fileName"},
	},
	"feishu.download_drive_export": {
		Method: "GET",
		Path:   "/drive/v1/export_tasks/file/download",
		Query:  []string{"fileToken", "fileName"},
	},
	"feishu.download_drive_file": {
		Method: "GET",
		Path:   "/drive/v1/files/download",
		Query:  []string{"fileToken", "fileName"},
	},
	"feishu.download_drive_preview": {
		Method: "GET",
		Path:   "/feishu/download_drive_preview",
		Query:  []string{"fileToken", "previewType", "version", "fileName"},
	},
	"feishu.download_message_resource": {
		Method: "GET",
		Path:   "/im/v1/messages/resources",
		Query:  []string{"messageId", "fileKey", "type", "fileName"},
	},
	"feishu.download_minutes_media": {
		Method: "GET",
		Path:   "/feishu/download_minutes_media",
		Query:  []string{"minuteToken", "fileName"},
	},
	"feishu.download_vc_note_transcript": {
		Method: "GET",
		Path:   "/feishu/download_vc_note_transcript",
		Query:  []string{"noteId", "format", "locale", "fileName"},
	},
	"feishu.enable_base_advanced_permissions": {
		Method: "POST",
		Path:   "/feishu/enable_base_advanced_permissions",
		Body:   []string{"baseToken"},
	},
	"feishu.enable_base_workflow": {
		Method: "POST",
		Path:   "/feishu/enable_base_workflow",
		Body:   []string{"baseToken", "workflowId"},
	},
	"feishu.export_whiteboard_svg": {
		Method: "POST",
		Path:   "/board/v1/whiteboards/{whiteboardToken}/export",
		PathMap: map[string]string{
			"{whiteboardToken}": "whiteboardToken",
		},
	},
	"feishu.fetch_document": {
		Method: "POST",
		Path:   "/docs_ai/v1/documents/{documentId}/fetch",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"format", "detail", "lang", "revisionId", "scope", "startBlockId", "endBlockId", "keyword", "contextBefore", "contextAfter", "maxDepth"},
	},
	"feishu.fetch_markdown_file": {
		Method: "GET",
		Path:   "/feishu/fetch_markdown_file",
		Query:  []string{"fileToken", "version"},
	},
	"feishu.fill_sheet_range": {
		Method: "POST",
		Path:   "/feishu/fill_sheet_range",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "sourceRange", "targetRange", "seriesType"},
	},
	"feishu.find_calendar_rooms": {
		Method: "POST",
		Path:   "/calendar/v4/freebusy/room_find",
		Body:   []string{"timeSlots", "attendeeUserIds", "attendeeChatIds", "city", "building", "floor", "roomName", "minCapacity", "maxCapacity", "timezone", "recurrence"},
	},
	"feishu.forward_mail": {
		Method: "POST",
		Path:   "/feishu/forward_mail",
		Body:   []string{"mailboxId", "messageId", "from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	},
	"feishu.freeze_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/freeze_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "dimension", "count"},
	},
	"feishu.get_approval": {
		Method: "GET",
		Path:   "/feishu/get_approval",
		Query:  []string{"approvalCode", "locale"},
	},
	"feishu.get_approval_instance": {
		Method: "GET",
		Path:   "/feishu/get_approval_instance",
		Query:  []string{"instanceCode", "locale", "userIdType"},
	},
	"feishu.get_base": {
		Method: "GET",
		Path:   "/feishu/get_base",
		Query:  []string{"appToken"},
	},
	"feishu.get_base_dashboard": {
		Method: "GET",
		Path:   "/feishu/get_base_dashboard",
		Query:  []string{"baseToken", "dashboardId"},
	},
	"feishu.get_base_dashboard_block": {
		Method: "GET",
		Path:   "/feishu/get_base_dashboard_block",
		Query:  []string{"baseToken", "dashboardId", "blockId", "userIdType"},
	},
	"feishu.get_base_dashboard_block_data": {
		Method: "GET",
		Path:   "/feishu/get_base_dashboard_block_data",
		Query:  []string{"baseToken", "blockId"},
	},
	"feishu.get_base_field": {
		Method: "GET",
		Path:   "/feishu/get_base_field",
		Query:  []string{"appToken", "tableId", "fieldId"},
	},
	"feishu.get_base_form": {
		Method: "GET",
		Path:   "/feishu/get_base_form",
		Query:  []string{"baseToken", "tableId", "formId"},
	},
	"feishu.get_base_form_detail": {
		Method: "GET",
		Path:   "/feishu/get_base_form_detail",
		Query:  []string{"shareToken"},
	},
	"feishu.get_base_record": {
		Method: "GET",
		Path:   "/feishu/get_base_record",
		Query:  []string{"appToken", "tableId", "recordId", "selectFields", "userIdType"},
	},
	"feishu.get_base_role": {
		Method: "GET",
		Path:   "/feishu/get_base_role",
		Query:  []string{"baseToken", "roleId"},
	},
	"feishu.get_base_table": {
		Method: "GET",
		Path:   "/feishu/get_base_table",
		Query:  []string{"appToken", "tableId"},
	},
	"feishu.get_base_view": {
		Method: "GET",
		Path:   "/feishu/get_base_view",
		Query:  []string{"appToken", "tableId", "viewId"},
	},
	"feishu.get_base_view_card": {
		Method: "GET",
		Path:   "/feishu/get_base_view_card",
		Query:  []string{"baseToken", "tableId", "viewId"},
	},
	"feishu.get_base_view_filter": {
		Method: "GET",
		Path:   "/feishu/get_base_view_filter",
		Query:  []string{"baseToken", "tableId", "viewId"},
	},
	"feishu.get_base_view_group": {
		Method: "GET",
		Path:   "/feishu/get_base_view_group",
		Query:  []string{"baseToken", "tableId", "viewId"},
	},
	"feishu.get_base_view_sort": {
		Method: "GET",
		Path:   "/feishu/get_base_view_sort",
		Query:  []string{"baseToken", "tableId", "viewId"},
	},
	"feishu.get_base_view_timebar": {
		Method: "GET",
		Path:   "/feishu/get_base_view_timebar",
		Query:  []string{"baseToken", "tableId", "viewId"},
	},
	"feishu.get_base_view_visible_fields": {
		Method: "GET",
		Path:   "/feishu/get_base_view_visible_fields",
		Query:  []string{"baseToken", "tableId", "viewId"},
	},
	"feishu.get_base_workflow": {
		Method: "GET",
		Path:   "/feishu/get_base_workflow",
		Query:  []string{"baseToken", "workflowId", "userIdType"},
	},
	"feishu.get_calendar_event": {
		Method: "GET",
		Path:   "/calendar/v4/calendars/events",
		Query:  []string{"calendarId", "eventId"},
	},
	"feishu.get_calendar_meeting_info": {
		Method: "POST",
		Path:   "/calendar/v4/calendars/events/mget_instance_relation_info",
		Body:   []string{"calendarId", "instanceIds"},
	},
	"feishu.get_cells": {
		Method: "GET",
		Path:   "/feishu/get_cells",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "ranges", "includeStyles", "renderFormulas", "skipHidden", "maxCharacters"},
	},
	"feishu.get_chat": {
		Method: "GET",
		Path:   "/im/v1/chats/{chatId}",
		PathMap: map[string]string{
			"{chatId}": "chatId",
		},
		Query: []string{"userIdType"},
	},
	"feishu.get_current_user": {
		Method: "GET",
		Path:   "/authen/v1/user_info",
	},
	"feishu.get_document": {
		Method: "GET",
		Path:   "/docx/v1/documents/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"feishu.get_document_content": {
		Method: "GET",
		Path:   "/docx/v1/documents/{documentId}/raw_content",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Query: []string{"lang"},
	},
	"feishu.get_document_creation": {
		Method: "GET",
		Path:   "/docs_ai/v1/async_tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
	},
	"feishu.get_document_revert_status": {
		Method: "GET",
		Path:   "/docs_ai/v1/documents/{documentId}/history/revert_status",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Query: []string{"taskId"},
	},
	"feishu.get_drive_export": {
		Method: "GET",
		Path:   "/drive/v1/export_tasks",
		Query:  []string{"exportHandle", "ticket", "sourceToken"},
	},
	"feishu.get_drive_import": {
		Method: "GET",
		Path:   "/drive/v1/import_tasks",
		Query:  []string{"ticket"},
	},
	"feishu.get_drive_task_status": {
		Method: "GET",
		Path:   "/drive/v1/files/task_check",
		Query:  []string{"taskId"},
	},
	"feishu.get_drive_version": {
		Method: "GET",
		Path:   "/feishu/get_drive_version",
		Query:  []string{"fileToken", "version", "fileName"},
	},
	"feishu.get_mail_message": {
		Method: "GET",
		Path:   "/feishu/get_mail_message",
		Query:  []string{"mailboxId", "messageId", "includeHtml"},
	},
	"feishu.get_mail_recall_detail": {
		Method: "GET",
		Path:   "/feishu/get_mail_recall_detail",
		Query:  []string{"mailboxId", "messageId"},
	},
	"feishu.get_mail_send_status": {
		Method: "GET",
		Path:   "/feishu/get_mail_send_status",
		Query:  []string{"mailboxId", "messageId"},
	},
	"feishu.get_mail_signature_detail": {
		Method: "GET",
		Path:   "/feishu/get_mail_signature_detail",
		Query:  []string{"mailboxId", "signatureId"},
	},
	"feishu.get_mail_thread": {
		Method: "GET",
		Path:   "/feishu/get_mail_thread",
		Query:  []string{"mailboxId", "threadId", "includeHtml", "includeSpamTrash"},
	},
	"feishu.get_minutes_detail": {
		Method: "GET",
		Path:   "/feishu/get_minutes_detail",
		Query:  []string{"minuteToken"},
	},
	"feishu.get_minutes_download_metadata": {
		Method: "GET",
		Path:   "/feishu/get_minutes_download_metadata",
		Query:  []string{"minuteToken"},
	},
	"feishu.get_minutes_summary": {
		Method: "GET",
		Path:   "/feishu/get_minutes_summary",
		Query:  []string{"minuteToken"},
	},
	"feishu.get_minutes_todos": {
		Method: "GET",
		Path:   "/feishu/get_minutes_todos",
		Query:  []string{"minuteToken"},
	},
	"feishu.get_minutes_transcript": {
		Method: "GET",
		Path:   "/feishu/get_minutes_transcript",
		Query:  []string{"minuteToken"},
	},
	"feishu.get_okr_comment": {
		Method: "GET",
		Path:   "/feishu/get_okr_comment",
		Query:  []string{"commentId", "userIdType"},
	},
	"feishu.get_okr_cycle_detail": {
		Method: "GET",
		Path:   "/feishu/get_okr_cycle_detail",
		Query:  []string{"cycleId", "userIdType"},
	},
	"feishu.get_okr_progress": {
		Method: "GET",
		Path:   "/feishu/get_okr_progress",
		Query:  []string{"progressId", "userIdType"},
	},
	"feishu.get_related_tasks": {
		Method: "GET",
		Path:   "/task/v2/task_v2/list_related_task",
		Query:  []string{"includeCompleted", "pageToken", "fetchAll", "maxPages", "userIdType"},
	},
	"feishu.get_sheet": {
		Method: "GET",
		Path:   "/feishu/get_sheet",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName"},
	},
	"feishu.get_sheet_changeset": {
		Method: "GET",
		Path:   "/feishu/get_sheet_changeset",
		Query:  []string{"spreadsheetToken", "startRevision", "endRevision"},
	},
	"feishu.get_sheet_dropdown": {
		Method: "GET",
		Path:   "/feishu/get_sheet_dropdown",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "range"},
	},
	"feishu.get_sheet_history_revert_status": {
		Method: "GET",
		Path:   "/feishu/get_sheet_history_revert_status",
		Query:  []string{"spreadsheetToken", "transactionId"},
	},
	"feishu.get_slide": {
		Method: "GET",
		Path:   "/slides_ai/v1/xml_presentations/slide",
		Query:  []string{"presentationToken", "presentationType", "slideId", "slideNumber", "revisionId"},
	},
	"feishu.get_slides_presentation": {
		Method: "GET",
		Path:   "/slides_ai/v1/xml_presentations",
		Query:  []string{"presentationToken", "presentationType", "revisionId", "removeAttributeIds"},
	},
	"feishu.get_slides_revert_status": {
		Method: "GET",
		Path:   "/slides_ai/v1/xml_presentations/history/revert_status",
		Query:  []string{"presentationToken", "presentationType", "taskId"},
	},
	"feishu.get_slides_screenshots": {
		Method: "GET",
		Path:   "/feishu/get_slides_screenshots",
		Query:  []string{"presentationToken", "slideIds", "slideNumbers"},
	},
	"feishu.get_task": {
		Method: "GET",
		Path:   "/task/v2/tasks",
		Query:  []string{"taskGuid", "userIdType"},
	},
	"feishu.get_typed_table": {
		Method: "GET",
		Path:   "/feishu/get_typed_table",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "range", "noHeader"},
	},
	"feishu.get_user": {
		Method: "GET",
		Path:   "/feishu/get_user",
		Query:  []string{"userIdType"},
	},
	"feishu.get_vc_meeting": {
		Method: "GET",
		Path:   "/feishu/get_vc_meeting",
		Query:  []string{"meetingId", "includeParticipants"},
	},
	"feishu.get_vc_meeting_note": {
		Method: "GET",
		Path:   "/feishu/get_vc_meeting_note",
		Query:  []string{"meetingId"},
	},
	"feishu.get_vc_note": {
		Method: "GET",
		Path:   "/feishu/get_vc_note",
		Query:  []string{"noteId"},
	},
	"feishu.get_vc_recording_metadata": {
		Method: "GET",
		Path:   "/feishu/get_vc_recording_metadata",
		Query:  []string{"meetingId"},
	},
	"feishu.get_wiki_node": {
		Method: "GET",
		Path:   "/wiki/v2/spaces/node_by_token",
		Query:  []string{"token"},
	},
	"feishu.get_wiki_space": {
		Method: "GET",
		Path:   "/wiki/v2/spaces",
		Query:  []string{"spaceId"},
	},
	"feishu.get_wiki_task": {
		Method: "GET",
		Path:   "/wiki/v2/tasks",
		Query:  []string{"taskId", "taskType"},
	},
	"feishu.get_workbook": {
		Method: "GET",
		Path:   "/feishu/get_workbook",
		Query:  []string{"spreadsheetToken"},
	},
	"feishu.group_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/group_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "groupState"},
	},
	"feishu.hide_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/hide_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "groupState"},
	},
	"feishu.insert_docs_media": {
		Method: "POST",
		Path:   "/feishu/insert_docs_media",
		Body:   []string{"documentId", "fileUrl", "fileName", "type", "align", "caption", "width", "height", "fileView"},
	},
	"feishu.insert_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/insert_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "position", "count", "inheritStyle"},
	},
	"feishu.inspect_drive_item": {
		Method: "POST",
		Path:   "/wiki/v2/spaces/node_by_token",
		Body:   []string{"token", "type"},
	},
	"feishu.list_active_vc_meetings": {
		Method: "GET",
		Path:   "/feishu/list_active_vc_meetings",
	},
	"feishu.list_app_slash_commands": {
		Method: "GET",
		Path:   "/feishu/list_app_slash_commands",
	},
	"feishu.list_approval_tasks": {
		Method: "GET",
		Path:   "/feishu/list_approval_tasks",
		Query:  []string{"topic", "definitionCode", "startTimestamp", "endTimestamp", "locale", "userIdType", "pageSize", "pageToken"},
	},
	"feishu.list_base_blocks": {
		Method: "GET",
		Path:   "/feishu/list_base_blocks",
		Query:  []string{"baseToken", "parentId", "type"},
	},
	"feishu.list_base_dashboard_blocks": {
		Method: "GET",
		Path:   "/feishu/list_base_dashboard_blocks",
		Query:  []string{"baseToken", "dashboardId", "pageSize", "pageToken"},
	},
	"feishu.list_base_dashboards": {
		Method: "GET",
		Path:   "/feishu/list_base_dashboards",
		Query:  []string{"baseToken", "pageSize", "pageToken"},
	},
	"feishu.list_base_fields": {
		Method: "GET",
		Path:   "/feishu/list_base_fields",
		Query:  []string{"appToken", "tableId", "offset", "limit"},
	},
	"feishu.list_base_form_questions": {
		Method: "GET",
		Path:   "/feishu/list_base_form_questions",
		Query:  []string{"baseToken", "tableId", "formId"},
	},
	"feishu.list_base_forms": {
		Method: "GET",
		Path:   "/feishu/list_base_forms",
		Query:  []string{"baseToken", "tableId", "pageSize", "pageToken"},
	},
	"feishu.list_base_record_history": {
		Method: "GET",
		Path:   "/feishu/list_base_record_history",
		Query:  []string{"baseToken", "tableId", "recordId", "maxVersion", "pageSize"},
	},
	"feishu.list_base_records": {
		Method: "GET",
		Path:   "/feishu/list_base_records",
		Query:  []string{"appToken", "tableId", "viewId", "fieldIds", "filter", "sort", "userIdType", "offset", "limit"},
	},
	"feishu.list_base_roles": {
		Method: "GET",
		Path:   "/feishu/list_base_roles",
		Query:  []string{"baseToken"},
	},
	"feishu.list_base_tables": {
		Method: "GET",
		Path:   "/feishu/list_base_tables",
		Query:  []string{"appToken", "offset", "limit"},
	},
	"feishu.list_base_views": {
		Method: "GET",
		Path:   "/feishu/list_base_views",
		Query:  []string{"appToken", "tableId", "offset", "limit"},
	},
	"feishu.list_base_workflows": {
		Method: "GET",
		Path:   "/feishu/list_base_workflows",
		Query:  []string{"baseToken", "status", "pageSize"},
	},
	"feishu.list_bitable_fields": {
		Method: "GET",
		Path:   "/bitable/v1/apps/{appToken}/tables/{tableId}/fields",
		PathMap: map[string]string{
			"{appToken}": "appToken",
			"{tableId}":  "tableId",
		},
		Query: []string{"viewId", "pageSize", "pageToken"},
	},
	"feishu.list_bitable_tables": {
		Method: "GET",
		Path:   "/bitable/v1/apps/{appToken}/tables",
		PathMap: map[string]string{
			"{appToken}": "appToken",
		},
		Query: []string{"pageSize", "pageToken"},
	},
	"feishu.list_calendar_agenda": {
		Method: "GET",
		Path:   "/calendar/v4/calendars/events/instance_view",
		Query:  []string{"calendarId", "startTime", "endTime"},
	},
	"feishu.list_chat_members": {
		Method: "GET",
		Path:   "/im/v1/chats/{chatId}/members",
		PathMap: map[string]string{
			"{chatId}": "chatId",
		},
		Query: []string{"memberIdType", "pageSize", "pageToken"},
	},
	"feishu.list_chats": {
		Method: "GET",
		Path:   "/im/v1/chats",
		Query:  []string{"userIdType", "sortType", "pageSize", "pageToken"},
	},
	"feishu.list_department_users": {
		Method: "GET",
		Path:   "/feishu/list_department_users",
		Query:  []string{"departmentId", "departmentIdType", "userIdType", "pageSize", "pageToken"},
	},
	"feishu.list_departments": {
		Method: "GET",
		Path:   "/feishu/list_departments",
		Query:  []string{"departmentId", "departmentIdType", "userIdType", "fetchChild", "pageSize", "pageToken"},
	},
	"feishu.list_document_blocks": {
		Method: "GET",
		Path:   "/docx/v1/documents/{documentId}/blocks",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Query: []string{"pageSize", "pageToken", "documentRevisionId", "userIdType"},
	},
	"feishu.list_document_history": {
		Method: "GET",
		Path:   "/docs_ai/v1/documents/{documentId}/histories",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Query: []string{"pageSize", "pageToken"},
	},
	"feishu.list_drive_comments": {
		Method: "GET",
		Path:   "/drive/v1/files/{fileToken}/comments",
		PathMap: map[string]string{
			"{fileToken}": "fileToken",
		},
		Query: []string{"fileType", "solved", "whole", "needReaction", "needRelation", "pageSize", "pageToken"},
	},
	"feishu.list_drive_files": {
		Method: "GET",
		Path:   "/drive/v1/files",
		Query:  []string{"folderToken", "pageSize", "pageToken", "orderBy", "direction"},
	},
	"feishu.list_drive_permissions": {
		Method: "GET",
		Path:   "/feishu/list_drive_permissions",
		Query:  []string{"token", "resourceType", "fields", "permType"},
	},
	"feishu.list_drive_previews": {
		Method: "GET",
		Path:   "/feishu/list_drive_previews",
		Query:  []string{"fileToken", "version"},
	},
	"feishu.list_drive_secure_labels": {
		Method: "GET",
		Path:   "/feishu/list_drive_secure_labels",
		Query:  []string{"pageSize", "pageToken", "language"},
	},
	"feishu.list_drive_versions": {
		Method: "GET",
		Path:   "/feishu/list_drive_versions",
		Query:  []string{"fileToken", "pageSize", "cursor"},
	},
	"feishu.list_feed_group_items": {
		Method: "GET",
		Path:   "/feishu/list_feed_group_items",
		Query:  []string{"pageSize", "pageToken", "fetchAll", "maxPages", "startTime", "endTime", "feedGroupId", "includeChatDetails"},
	},
	"feishu.list_feed_groups": {
		Method: "GET",
		Path:   "/feishu/list_feed_groups",
		Query:  []string{"pageSize", "pageToken", "fetchAll", "maxPages", "startTime", "endTime"},
	},
	"feishu.list_feed_shortcuts": {
		Method: "GET",
		Path:   "/feishu/list_feed_shortcuts",
		Query:  []string{"pageToken", "includeDetails"},
	},
	"feishu.list_initiated_approval_instances": {
		Method: "GET",
		Path:   "/feishu/list_initiated_approval_instances",
		Query:  []string{"definitionCode", "startTimestamp", "endTimestamp", "locale", "userIdType", "pageSize", "pageToken"},
	},
	"feishu.list_mail_messages": {
		Method: "GET",
		Path:   "/feishu/list_mail_messages",
		Query:  []string{"mailboxId", "folderId", "labelId", "onlyUnread", "pageSize", "pageToken"},
	},
	"feishu.list_mail_signatures": {
		Method: "GET",
		Path:   "/feishu/list_mail_signatures",
		Query:  []string{"mailboxId"},
	},
	"feishu.list_message_flags": {
		Method: "GET",
		Path:   "/feishu/list_message_flags",
		Query:  []string{"pageSize", "pageToken", "fetchAll", "maxPages", "includeMessages"},
	},
	"feishu.list_messages": {
		Method: "GET",
		Path:   "/im/v1/messages",
		Query:  []string{"containerIdType", "containerId", "startTime", "endTime", "sortType", "pageSize", "pageToken"},
	},
	"feishu.list_okr_alignments": {
		Method: "GET",
		Path:   "/feishu/list_okr_alignments",
		Query:  []string{"objectiveId", "alignType", "userIdType", "departmentIdType", "pageSize", "pageToken"},
	},
	"feishu.list_okr_categories": {
		Method: "GET",
		Path:   "/feishu/list_okr_categories",
		Query:  []string{"ownerType", "pageSize", "pageToken"},
	},
	"feishu.list_okr_comments": {
		Method: "GET",
		Path:   "/feishu/list_okr_comments",
		Query:  []string{"targetType", "targetId", "pageSize", "pageToken", "userIdType"},
	},
	"feishu.list_okr_cycles": {
		Method: "GET",
		Path:   "/feishu/list_okr_cycles",
		Query:  []string{"userIdType", "pageSize", "pageToken"},
	},
	"feishu.list_okr_progress": {
		Method: "GET",
		Path:   "/feishu/list_okr_progress",
		Query:  []string{"targetType", "targetId", "userIdType", "departmentIdType", "pageSize", "pageToken"},
	},
	"feishu.list_sheet_charts": {
		Method: "GET",
		Path:   "/feishu/list_sheet_charts",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.list_sheet_conditional_formats": {
		Method: "GET",
		Path:   "/feishu/list_sheet_conditional_formats",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.list_sheet_filter_views": {
		Method: "GET",
		Path:   "/feishu/list_sheet_filter_views",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.list_sheet_filters": {
		Method: "GET",
		Path:   "/feishu/list_sheet_filters",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName"},
	},
	"feishu.list_sheet_float_images": {
		Method: "GET",
		Path:   "/feishu/list_sheet_float_images",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.list_sheet_history": {
		Method: "GET",
		Path:   "/feishu/list_sheet_history",
		Query:  []string{"spreadsheetToken", "endVersion"},
	},
	"feishu.list_sheet_pivot_tables": {
		Method: "GET",
		Path:   "/feishu/list_sheet_pivot_tables",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.list_sheet_sparklines": {
		Method: "GET",
		Path:   "/feishu/list_sheet_sparklines",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "objectId"},
	},
	"feishu.list_slides_history": {
		Method: "GET",
		Path:   "/slides_ai/v1/xml_presentations/histories",
		Query:  []string{"presentationToken", "presentationType", "pageSize", "pageToken"},
	},
	"feishu.list_tasks": {
		Method: "GET",
		Path:   "/task/v2/tasks",
		Query:  []string{"completed", "type", "pageSize", "pageToken", "userIdType"},
	},
	"feishu.list_thread_messages": {
		Method: "GET",
		Path:   "/feishu/list_thread_messages",
		Query:  []string{"threadId", "startTime", "endTime", "pageSize", "pageToken", "sortType"},
	},
	"feishu.list_vc_meeting_events": {
		Method: "GET",
		Path:   "/vc/v1/bots/events",
		Query:  []string{"meetingId", "startTime", "endTime", "pageSize", "pageToken"},
	},
	"feishu.list_whiteboard_nodes": {
		Method: "GET",
		Path:   "/board/v1/whiteboards/{whiteboardToken}/nodes",
		PathMap: map[string]string{
			"{whiteboardToken}": "whiteboardToken",
		},
	},
	"feishu.list_wiki_members": {
		Method: "GET",
		Path:   "/wiki/v2/spaces/members",
		Query:  []string{"spaceId", "pageSize", "pageToken"},
	},
	"feishu.list_wiki_nodes": {
		Method: "GET",
		Path:   "/wiki/v2/spaces/nodes",
		Query:  []string{"spaceId", "parentNodeToken", "pageSize", "pageToken"},
	},
	"feishu.list_wiki_spaces": {
		Method: "GET",
		Path:   "/wiki/v2/spaces",
		Query:  []string{"pageSize", "pageToken"},
	},
	"feishu.manage_minutes_todos": {
		Method: "POST",
		Path:   "/feishu/manage_minutes_todos",
		Body:   []string{"minuteToken", "todos"},
	},
	"feishu.manage_task_assignees": {
		Method: "POST",
		Path:   "/task/v2/tasks",
		Body:   []string{"taskGuid", "operation", "assigneeIds", "clientToken", "userIdType"},
	},
	"feishu.manage_task_followers": {
		Method: "POST",
		Path:   "/task/v2/tasks",
		Body:   []string{"taskGuid", "operation", "followerIds", "clientToken", "userIdType"},
	},
	"feishu.manage_task_reminders": {
		Method: "POST",
		Path:   "/task/v2/tasks/add_reminders",
		Body:   []string{"taskGuid", "operation", "offsetsMinutes", "reminderIds", "userIdType"},
	},
	"feishu.manage_tasklist_members": {
		Method: "POST",
		Path:   "/task/v2/tasklists",
		Body:   []string{"tasklistGuid", "operation", "members", "userIdType"},
	},
	"feishu.merge_sheet_range": {
		Method: "POST",
		Path:   "/feishu/merge_sheet_range",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "mergeType"},
	},
	"feishu.modify_mail_messages": {
		Method: "POST",
		Path:   "/feishu/modify_mail_messages",
		Body:   []string{"mailboxId", "messageIds", "addLabelIds", "removeLabelIds", "targetFolderId"},
	},
	"feishu.move_base_block": {
		Method: "POST",
		Path:   "/feishu/move_base_block",
		Body:   []string{"baseToken", "blockId", "parentId", "beforeId", "afterId"},
	},
	"feishu.move_drive_item": {
		Method: "POST",
		Path:   "/drive/v1/files/{fileToken}/move",
		PathMap: map[string]string{
			"{fileToken}": "fileToken",
		},
		Body: []string{"type", "folderToken"},
	},
	"feishu.move_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/move_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sourceRange", "target"},
	},
	"feishu.move_sheet_range": {
		Method: "POST",
		Path:   "/feishu/move_sheet_range",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "sourceRange", "targetRange", "targetSheetId", "pasteType"},
	},
	"feishu.move_wiki_node": {
		Method: "POST",
		Path:   "/wiki/v2/spaces/nodes/move",
		Body:   []string{"spaceId", "nodeToken", "targetSpaceId", "targetParentToken"},
	},
	"feishu.overwrite_markdown_file": {
		Method: "POST",
		Path:   "/feishu/overwrite_markdown_file",
		Body:   []string{"fileToken", "markdown", "fileName"},
	},
	"feishu.patch_markdown_file": {
		Method: "POST",
		Path:   "/feishu/patch_markdown_file",
		Body:   []string{"fileToken", "pattern", "replacement", "regex", "fileName"},
	},
	"feishu.patch_okr": {
		Method: "POST",
		Path:   "/feishu/patch_okr",
		Body:   []string{"targetType", "targetId", "text", "mentions", "notes", "score", "deadline", "userIdType"},
	},
	"feishu.preview_docs_media": {
		Method: "GET",
		Path:   "/feishu/preview_docs_media",
		Query:  []string{"token", "fileName"},
	},
	"feishu.put_typed_table": {
		Method: "POST",
		Path:   "/feishu/put_typed_table",
		Body:   []string{"spreadsheetToken", "table"},
	},
	"feishu.query_base_data": {
		Method: "GET",
		Path:   "/feishu/query_base_data",
		Query:  []string{"appToken", "dsl"},
	},
	"feishu.query_calendar_freebusy": {
		Method: "POST",
		Path:   "/calendar/v4/freebusy/list",
		Body:   []string{"userIdType", "startTime", "endTime", "includeRsvpStatus"},
	},
	"feishu.query_feed_group_items": {
		Method: "GET",
		Path:   "/feishu/query_feed_group_items",
		Query:  []string{"feedGroupId", "feedIds", "includeChatDetails"},
	},
	"feishu.query_my_attendance_tasks": {
		Method: "POST",
		Path:   "/attendance/v1/user_tasks/query",
		Body:   []string{"checkDateFrom", "checkDateTo", "needOvertimeResult", "includeTerminatedUser", "ignoreInvalidUsers"},
	},
	"feishu.recall_sent_mail": {
		Method: "POST",
		Path:   "/feishu/recall_sent_mail",
		Body:   []string{"mailboxId", "messageId"},
	},
	"feishu.reject_approval_task": {
		Method: "POST",
		Path:   "/feishu/reject_approval_task",
		Body:   []string{"instanceCode", "taskId", "comment"},
	},
	"feishu.remind_approval_tasks": {
		Method: "POST",
		Path:   "/feishu/remind_approval_tasks",
		Body:   []string{"instanceCode", "taskIds", "comment"},
	},
	"feishu.remove_base_attachments": {
		Method: "POST",
		Path:   "/remove_attachments",
		Body:   []string{"appToken", "tableId", "recordId", "fieldId", "fileTokens"},
	},
	"feishu.remove_chat_members": {
		Method: "POST",
		Path:   "/feishu/remove_chat_members",
		Body:   []string{"chatId", "memberIdType", "memberIds"},
	},
	"feishu.remove_drive_permission": {
		Method: "DELETE",
		Path:   "/{memberId}",
		PathMap: map[string]string{
			"{memberId}": "memberId",
		},
		Body: []string{"token", "resourceType", "memberType", "permType"},
	},
	"feishu.remove_feed_shortcuts": {
		Method: "POST",
		Path:   "/feishu/remove_feed_shortcuts",
		Body:   []string{"chatIds"},
	},
	"feishu.remove_wiki_member": {
		Method: "DELETE",
		Path:   "/wiki/v2/spaces/members",
		Body:   []string{"spaceId", "memberId", "memberType", "memberRole"},
	},
	"feishu.rename_base_block": {
		Method: "POST",
		Path:   "/feishu/rename_base_block",
		Body:   []string{"baseToken", "blockId", "name"},
	},
	"feishu.rename_base_view": {
		Method: "POST",
		Path:   "/feishu/rename_base_view",
		Body:   []string{"baseToken", "tableId", "viewId", "name"},
	},
	"feishu.render_slide_screenshot": {
		Method: "GET",
		Path:   "/feishu/render_slide_screenshot",
		Query:  []string{"content", "fileName"},
	},
	"feishu.reopen_okr_comment": {
		Method: "POST",
		Path:   "/feishu/reopen_okr_comment",
		Body:   []string{"commentId", "userIdType"},
	},
	"feishu.reopen_task": {
		Method: "PATCH",
		Path:   "/task/v2/tasks",
		Body:   []string{"taskGuid", "userIdType"},
	},
	"feishu.reorder_okrs": {
		Method: "POST",
		Path:   "/feishu/reorder_okrs",
		Body:   []string{"targetType", "parentId", "orderedIds"},
	},
	"feishu.replace_cells": {
		Method: "POST",
		Path:   "/feishu/replace_cells",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "searchTerm", "replacement", "range", "options"},
	},
	"feishu.replace_minutes_speaker": {
		Method: "POST",
		Path:   "/feishu/replace_minutes_speaker",
		Body:   []string{"minuteToken", "fromSpeakerId", "fromUserId", "toUserId"},
	},
	"feishu.replace_minutes_summary": {
		Method: "POST",
		Path:   "/feishu/replace_minutes_summary",
		Body:   []string{"minuteToken", "summary"},
	},
	"feishu.replace_minutes_words": {
		Method: "POST",
		Path:   "/feishu/replace_minutes_words",
		Body:   []string{"minuteToken", "replacements"},
	},
	"feishu.replace_slide_elements": {
		Method: "POST",
		Path:   "/slides_ai/v1/xml_presentations/slide/replace",
		Body:   []string{"presentationToken", "presentationType", "slideId", "parts", "revisionId", "transactionId"},
	},
	"feishu.replace_slides": {
		Method: "POST",
		Path:   "/slides_ai/v1/xml_presentations/slide",
		Body:   []string{"presentationToken", "presentationType", "pages", "revisionId"},
	},
	"feishu.reply_all_mail": {
		Method: "POST",
		Path:   "/feishu/reply_all_mail",
		Body:   []string{"mailboxId", "messageId", "from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	},
	"feishu.reply_calendar_event": {
		Method: "POST",
		Path:   "/calendar/v4/calendars/events/reply",
		Body:   []string{"calendarId", "eventId", "status"},
	},
	"feishu.reply_mail": {
		Method: "POST",
		Path:   "/feishu/reply_mail",
		Body:   []string{"mailboxId", "messageId", "from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	},
	"feishu.reply_message": {
		Method: "POST",
		Path:   "/im/v1/messages/{messageId}/reply",
		PathMap: map[string]string{
			"{messageId}": "messageId",
		},
		Body: []string{"msgType", "content", "replyInThread", "uuid"},
	},
	"feishu.resize_sheet_range": {
		Method: "POST",
		Path:   "/feishu/resize_sheet_range",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "dimension", "range", "type", "pixels"},
	},
	"feishu.revert_document": {
		Method: "POST",
		Path:   "/docs_ai/v1/documents/{documentId}/history/revert",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"historyVersionId", "waitTimeoutMs"},
	},
	"feishu.revert_drive_version": {
		Method: "POST",
		Path:   "/feishu/revert_drive_version",
		Body:   []string{"fileToken", "version"},
	},
	"feishu.revert_sheet_history": {
		Method: "POST",
		Path:   "/feishu/revert_sheet_history",
		Body:   []string{"spreadsheetToken", "historyVersionId"},
	},
	"feishu.revert_slides_history": {
		Method: "POST",
		Path:   "/slides_ai/v1/xml_presentations/history/revert",
		Body:   []string{"presentationToken", "presentationType", "historyVersionId"},
	},
	"feishu.rollback_approval_task": {
		Method: "POST",
		Path:   "/feishu/rollback_approval_task",
		Body:   []string{"instanceCode", "taskId", "nodeIds", "comment"},
	},
	"feishu.search_approvals": {
		Method: "GET",
		Path:   "/feishu/search_approvals",
		Query:  []string{"keyword", "locale", "pageSize", "pageToken"},
	},
	"feishu.search_base_field_options": {
		Method: "GET",
		Path:   "/feishu/search_base_field_options",
		Query:  []string{"appToken", "tableId", "fieldId", "keyword", "offset", "limit"},
	},
	"feishu.search_base_records": {
		Method: "GET",
		Path:   "/feishu/search_base_records",
		Query:  []string{"appToken", "tableId", "keyword", "searchFields", "selectFields", "viewId", "filter", "sort", "userIdType", "offset", "limit"},
	},
	"feishu.search_bitable_records": {
		Method: "POST",
		Path:   "/bitable/v1/apps/{appToken}/tables/{tableId}/records/search",
		PathMap: map[string]string{
			"{appToken}": "appToken",
			"{tableId}":  "tableId",
		},
		Query: []string{"pageToken"},
		Body:  []string{"viewId", "fieldNames", "filter", "sort", "pageSize", "userIdType"},
	},
	"feishu.search_calendar_events": {
		Method: "POST",
		Path:   "/calendar/v4/calendars/events/search_event",
		Query:  []string{"pageToken"},
		Body:   []string{"calendarId", "query", "startTime", "endTime", "attendeeIds", "pageSize"},
	},
	"feishu.search_cells": {
		Method: "GET",
		Path:   "/feishu/search_cells",
		Query:  []string{"spreadsheetToken", "sheetId", "sheetName", "searchTerm", "range", "options", "offset", "maxMatches"},
	},
	"feishu.search_chats": {
		Method: "GET",
		Path:   "/im/v1/chats/search",
		Query:  []string{"query", "userIdType", "pageSize", "pageToken"},
	},
	"feishu.search_documents": {
		Method: "POST",
		Path:   "/search/v2/doc_wiki/search",
		Query:  []string{"pageToken"},
		Body:   []string{"query", "docFilter", "wikiFilter", "pageSize"},
	},
	"feishu.search_drive_items": {
		Method: "POST",
		Path:   "/search/v2/doc_wiki/search",
		Query:  []string{"pageToken"},
		Body:   []string{"query", "docFilter", "wikiFilter", "pageSize"},
	},
	"feishu.search_mail_messages": {
		Method: "GET",
		Path:   "/feishu/search_mail_messages",
		Query:  []string{"mailboxId", "query", "from", "to", "cc", "bcc", "subject", "folder", "label", "unread", "hasAttachment", "startTime", "endTime", "pageSize", "pageToken"},
	},
	"feishu.search_messages": {
		Method: "GET",
		Path:   "/feishu/search_messages",
		Query:  []string{"query", "chatIds", "senderIds", "attachmentType", "chatType", "senderType", "excludeSenderType", "isAtMe", "atUserIds", "startTime", "endTime", "pageSize", "pageToken"},
	},
	"feishu.search_minutes": {
		Method: "GET",
		Path:   "/feishu/search_minutes",
		Query:  []string{"query", "ownerIds", "participantIds", "startTime", "endTime", "pageSize", "pageToken"},
	},
	"feishu.search_tasklists": {
		Method: "POST",
		Path:   "/task/v2/tasklists/search",
		Query:  []string{"pageToken"},
		Body:   []string{"query", "ownerIds", "userIdType"},
	},
	"feishu.search_tasks": {
		Method: "POST",
		Path:   "/task/v2/tasks/search",
		Query:  []string{"pageToken"},
		Body:   []string{"query", "creatorIds", "assigneeIds", "followerIds", "completed", "dueStart", "dueEnd", "userIdType"},
	},
	"feishu.search_users": {
		Method: "GET",
		Path:   "/feishu/search_users",
		Query:  []string{"query", "userIds", "leftOrganization", "hasChatted", "excludeExternalUsers", "hasEnterpriseEmail", "pageSize"},
	},
	"feishu.search_vc_meetings": {
		Method: "GET",
		Path:   "/feishu/search_vc_meetings",
		Query:  []string{"query", "participantIds", "organizerIds", "roomIds", "startTime", "endTime", "pageSize", "pageToken"},
	},
	"feishu.send_mail": {
		Method: "POST",
		Path:   "/feishu/send_mail",
		Body:   []string{"mailboxId", "from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	},
	"feishu.send_mail_draft": {
		Method: "POST",
		Path:   "/feishu/send_mail_draft",
		Body:   []string{"mailboxId", "draftId", "sendTime"},
	},
	"feishu.send_mail_read_receipt": {
		Method: "POST",
		Path:   "/feishu/send_mail_read_receipt",
		Body:   []string{"mailboxId", "messageId", "from", "language"},
	},
	"feishu.send_rich_message": {
		Method: "POST",
		Path:   "/feishu/send_rich_message",
		Body:   []string{"receiveId", "receiveIdType", "contentKind", "text", "markdown", "imageKey", "imageUrl", "fileKey", "fileUrl", "fileName", "fileType", "videoCoverKey", "videoCoverUrl", "rawMsgType", "rawContent", "idempotencyKey"},
	},
	"feishu.send_vc_meeting_message": {
		Method: "POST",
		Path:   "/vc/v1/bots/message",
		Body:   []string{"meetingId", "messageType", "content", "uuid"},
	},
	"feishu.set_base_view_card": {
		Method: "POST",
		Path:   "/feishu/set_base_view_card",
		Body:   []string{"baseToken", "tableId", "viewId", "config"},
	},
	"feishu.set_base_view_filter": {
		Method: "POST",
		Path:   "/feishu/set_base_view_filter",
		Body:   []string{"baseToken", "tableId", "viewId", "config"},
	},
	"feishu.set_base_view_group": {
		Method: "POST",
		Path:   "/feishu/set_base_view_group",
		Body:   []string{"baseToken", "tableId", "viewId", "config"},
	},
	"feishu.set_base_view_sort": {
		Method: "POST",
		Path:   "/feishu/set_base_view_sort",
		Body:   []string{"baseToken", "tableId", "viewId", "config"},
	},
	"feishu.set_base_view_timebar": {
		Method: "POST",
		Path:   "/feishu/set_base_view_timebar",
		Body:   []string{"baseToken", "tableId", "viewId", "config"},
	},
	"feishu.set_base_view_visible_fields": {
		Method: "POST",
		Path:   "/feishu/set_base_view_visible_fields",
		Body:   []string{"baseToken", "tableId", "viewId", "config"},
	},
	"feishu.set_cells": {
		Method: "POST",
		Path:   "/feishu/set_cells",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "cells", "allowOverwrite", "copyToRange"},
	},
	"feishu.set_sheet_cell_image": {
		Method: "POST",
		Path:   "/feishu/set_sheet_cell_image",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "imageUrl", "fileName", "allowOverwrite"},
	},
	"feishu.set_sheet_dropdown": {
		Method: "POST",
		Path:   "/feishu/set_sheet_dropdown",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "options", "sourceRange", "colors", "multiple", "highlight"},
	},
	"feishu.set_task_ancestor": {
		Method: "POST",
		Path:   "/task/v2/tasks/set_ancestor_task",
		Body:   []string{"taskGuid", "ancestorGuid", "userIdType"},
	},
	"feishu.share_mail_to_chat": {
		Method: "POST",
		Path:   "/feishu/share_mail_to_chat",
		Body:   []string{"mailboxId", "messageId", "threadId", "receiveId", "receiveIdType"},
	},
	"feishu.solve_okr_comment": {
		Method: "POST",
		Path:   "/feishu/solve_okr_comment",
		Body:   []string{"commentId", "userIdType"},
	},
	"feishu.sort_sheet_range": {
		Method: "POST",
		Path:   "/feishu/sort_sheet_range",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "sortConditions", "hasHeader"},
	},
	"feishu.submit_base_form": {
		Method: "POST",
		Path:   "/feishu/submit_base_form",
		Body:   []string{"shareToken", "content"},
	},
	"feishu.submit_drive_export": {
		Method: "POST",
		Path:   "/drive/v1/export_tasks",
		Body:   []string{"token", "type", "fileExtension", "subId", "onlySchema"},
	},
	"feishu.submit_drive_import": {
		Method: "POST",
		Path:   "/drive/v1/import_tasks",
		Body:   []string{"fileUrl", "fileName", "fileExtension", "type", "folderToken", "name", "targetToken"},
	},
	"feishu.submit_wiki_move_to_drive": {
		Method: "POST",
		Path:   "/wiki/v2/nodes/move_wiki_to_docs",
		Body:   []string{"nodeToken", "folderToken"},
	},
	"feishu.subscribe_mail_events": {
		Method: "POST",
		Path:   "/feishu/subscribe_mail_events",
		Body:   []string{"mailboxId"},
	},
	"feishu.suggest_calendar_times": {
		Method: "POST",
		Path:   "/calendar/v4/freebusy/suggestion",
		Body:   []string{"timeRanges", "durationMinutes", "attendeeUserIds", "attendeeChatIds"},
	},
	"feishu.transfer_approval_task": {
		Method: "POST",
		Path:   "/feishu/transfer_approval_task",
		Body:   []string{"instanceCode", "taskId", "transferUserId", "comment", "userIdType"},
	},
	"feishu.trash_mail_messages": {
		Method: "POST",
		Path:   "/feishu/trash_mail_messages",
		Body:   []string{"mailboxId", "messageIds"},
	},
	"feishu.triage_mail_messages": {
		Method: "GET",
		Path:   "/feishu/triage_mail_messages",
		Query:  []string{"mailboxId", "query", "folderId", "labelId", "folder", "label", "from", "to", "cc", "bcc", "subject", "unread", "hasAttachment", "startTime", "endTime", "includeLabels", "maxResults", "pageToken"},
	},
	"feishu.ungroup_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/ungroup_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "groupState"},
	},
	"feishu.unhide_sheet_dimension": {
		Method: "POST",
		Path:   "/feishu/unhide_sheet_dimension",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "groupState"},
	},
	"feishu.unmerge_sheet_range": {
		Method: "POST",
		Path:   "/feishu/unmerge_sheet_range",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "range", "mergeType"},
	},
	"feishu.unsubscribe_mail_events": {
		Method: "POST",
		Path:   "/feishu/unsubscribe_mail_events",
		Body:   []string{"mailboxId"},
	},
	"feishu.update_app_slash_command": {
		Method: "PATCH",
		Path:   "/application/v7/app_slash_commands",
		Body:   []string{"commandId", "command", "description", "descriptionI18n", "iconKey"},
	},
	"feishu.update_base_dashboard": {
		Method: "POST",
		Path:   "/feishu/update_base_dashboard",
		Body:   []string{"baseToken", "dashboardId", "name", "themeStyle"},
	},
	"feishu.update_base_dashboard_block": {
		Method: "POST",
		Path:   "/feishu/update_base_dashboard_block",
		Body:   []string{"baseToken", "dashboardId", "blockId", "name", "dataConfig", "userIdType"},
	},
	"feishu.update_base_field": {
		Method: "POST",
		Path:   "/feishu/update_base_field",
		Body:   []string{"appToken", "tableId", "fieldId", "field"},
	},
	"feishu.update_base_form": {
		Method: "POST",
		Path:   "/feishu/update_base_form",
		Body:   []string{"baseToken", "tableId", "formId", "name", "description"},
	},
	"feishu.update_base_form_questions": {
		Method: "POST",
		Path:   "/feishu/update_base_form_questions",
		Body:   []string{"baseToken", "tableId", "formId", "questions"},
	},
	"feishu.update_base_record": {
		Method: "POST",
		Path:   "/feishu/update_base_record",
		Body:   []string{"appToken", "tableId", "recordId", "fields", "userIdType"},
	},
	"feishu.update_base_role": {
		Method: "POST",
		Path:   "/feishu/update_base_role",
		Body:   []string{"baseToken", "roleId", "changes"},
	},
	"feishu.update_base_table": {
		Method: "POST",
		Path:   "/feishu/update_base_table",
		Body:   []string{"appToken", "tableId", "name"},
	},
	"feishu.update_base_workflow": {
		Method: "POST",
		Path:   "/feishu/update_base_workflow",
		Body:   []string{"baseToken", "workflowId", "workflow"},
	},
	"feishu.update_calendar_event": {
		Method: "PATCH",
		Path:   "/attendees/batch_delete",
		Body:   []string{"calendarId", "eventId", "summary", "description", "startTime", "endTime", "timezone", "isAllDay", "visibility", "attendeeAbility", "freeBusyStatus", "location", "recurrence", "reminders", "addAttendees", "removeAttendeeIds", "notifyAttendees"},
	},
	"feishu.update_chat": {
		Method: "POST",
		Path:   "/feishu/update_chat",
		Body:   []string{"chatId", "name", "description", "userIdType"},
	},
	"feishu.update_document": {
		Method: "PUT",
		Path:   "/docs_ai/v1/documents/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"command", "format", "content", "pattern", "blockId", "sourceBlockIds", "revisionId", "referenceMap"},
	},
	"feishu.update_document_cover": {
		Method: "POST",
		Path:   "/feishu/update_document_cover",
		Body:   []string{"documentId", "fileUrl", "fileName", "offsetRatioX", "offsetRatioY"},
	},
	"feishu.update_drive_comment": {
		Method: "POST",
		Path:   "/feishu/update_drive_comment",
		Body:   []string{"fileToken", "fileType", "commentId", "solved"},
	},
	"feishu.update_drive_permission": {
		Method: "PUT",
		Path:   "/{memberId}",
		PathMap: map[string]string{
			"{memberId}": "memberId",
		},
		Body: []string{"token", "resourceType", "memberType", "permission", "needNotification"},
	},
	"feishu.update_drive_secure_label": {
		Method: "POST",
		Path:   "/feishu/update_drive_secure_label",
		Body:   []string{"token", "type", "labelId"},
	},
	"feishu.update_mail_draft": {
		Method: "POST",
		Path:   "/feishu/update_mail_draft",
		Body:   []string{"mailboxId", "draftId", "from", "to", "cc", "bcc", "subject", "text", "html", "attachments"},
	},
	"feishu.update_mail_template": {
		Method: "POST",
		Path:   "/feishu/update_mail_template",
		Body:   []string{"mailboxId", "templateId", "name", "subject", "templateContent", "isPlainText", "to", "cc", "bcc", "attachments", "attachmentsMode"},
	},
	"feishu.update_minutes_title": {
		Method: "POST",
		Path:   "/feishu/update_minutes_title",
		Body:   []string{"minuteToken", "topic"},
	},
	"feishu.update_okr_comment": {
		Method: "POST",
		Path:   "/feishu/update_okr_comment",
		Body:   []string{"commentId", "content", "userIdType"},
	},
	"feishu.update_okr_indicator": {
		Method: "POST",
		Path:   "/feishu/update_okr_indicator",
		Body:   []string{"targetType", "targetId", "currentValue"},
	},
	"feishu.update_okr_progress": {
		Method: "POST",
		Path:   "/feishu/update_okr_progress",
		Body:   []string{"progressId", "content", "percent", "status", "userIdType"},
	},
	"feishu.update_okr_weights": {
		Method: "POST",
		Path:   "/feishu/update_okr_weights",
		Body:   []string{"targetType", "parentId", "weights"},
	},
	"feishu.update_sheet": {
		Method: "POST",
		Path:   "/feishu/update_sheet",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "title", "index", "hidden", "tabColor"},
	},
	"feishu.update_sheet_chart": {
		Method: "POST",
		Path:   "/feishu/update_sheet_chart",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId", "properties"},
	},
	"feishu.update_sheet_conditional_format": {
		Method: "POST",
		Path:   "/feishu/update_sheet_conditional_format",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId", "properties"},
	},
	"feishu.update_sheet_dropdowns": {
		Method: "POST",
		Path:   "/feishu/update_sheet_dropdowns",
		Body:   []string{"spreadsheetToken", "ranges", "validation"},
	},
	"feishu.update_sheet_filter": {
		Method: "POST",
		Path:   "/feishu/update_sheet_filter",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId", "properties"},
	},
	"feishu.update_sheet_filter_view": {
		Method: "POST",
		Path:   "/feishu/update_sheet_filter_view",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId", "properties"},
	},
	"feishu.update_sheet_float_image": {
		Method: "POST",
		Path:   "/feishu/update_sheet_float_image",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId", "properties"},
	},
	"feishu.update_sheet_pivot_table": {
		Method: "POST",
		Path:   "/feishu/update_sheet_pivot_table",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId", "properties"},
	},
	"feishu.update_sheet_sparkline": {
		Method: "POST",
		Path:   "/feishu/update_sheet_sparkline",
		Body:   []string{"spreadsheetToken", "sheetId", "sheetName", "objectId", "properties"},
	},
	"feishu.update_task": {
		Method: "PATCH",
		Path:   "/task/v2/tasks",
		Body:   []string{"taskGuid", "summary", "description", "start", "due", "clearStart", "clearDue", "userIdType"},
	},
	"feishu.upload_base_attachments": {
		Method: "POST",
		Path:   "/append_attachments",
		Body:   []string{"appToken", "tableId", "recordId", "fieldId", "files"},
	},
	"feishu.upload_docs_media": {
		Method: "POST",
		Path:   "/feishu/upload_docs_media",
		Body:   []string{"fileUrl", "fileName", "parentType", "parentNode", "documentId"},
	},
	"feishu.upload_drive_file": {
		Method: "GET",
		Path:   "/drive/v1/{endpoint}/upload_all",
		PathMap: map[string]string{
			"{endpoint}": "endpoint",
		},
		Query: []string{"fileUrl", "fileName", "folderToken", "wikiToken", "existingFileToken"},
	},
	"feishu.upload_minutes_media": {
		Method: "POST",
		Path:   "/feishu/upload_minutes_media",
		Body:   []string{"fileUrl", "fileName", "folderToken"},
	},
	"feishu.upload_okr_image": {
		Method: "POST",
		Path:   "/feishu/upload_okr_image",
		Body:   []string{"targetId", "targetType", "fileUrl", "fileName"},
	},
	"feishu.upload_slides_media": {
		Method: "POST",
		Path:   "/feishu/upload_slides_media",
		Body:   []string{"presentationToken", "presentationType", "fileUrl", "fileName"},
	},
	"feishu.upload_task_attachment": {
		Method: "POST",
		Path:   "/feishu/upload_task_attachment",
		Body:   []string{"resourceId", "resourceType", "userIdType", "fileUrl", "fileName"},
	},
	"feishu.upsert_base_record": {
		Method: "POST",
		Path:   "/feishu/upsert_base_record",
		Body:   []string{"appToken", "tableId", "recordId", "fields", "userIdType"},
	},
	"feishu.verify_sheet_formulas": {
		Method: "GET",
		Path:   "/feishu/verify_sheet_formulas",
		Query:  []string{"spreadsheetToken", "sheetIds", "sheetNames", "ranges", "maxLocations"},
	},
}

type FeishuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFeishuExecutor() *FeishuExecutor {
	return &FeishuExecutor{client: http.DefaultClient, baseURL: feishuAPIBaseURL}
}

func (e *FeishuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := feishuRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Feishu")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range feishuRequiredFields[req.ActionID] {
		if err := feishuRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := feishuRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := feishuPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := feishuPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := feishuBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(feishuStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Feishu"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Feishu"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func feishuBuildBody(input map[string]any, route FeishuRoute, secret string) (any, error) {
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

func feishuRequireField(input map[string]any, name string) error {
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

func feishuPathValue(input map[string]any, name string) (string, error) {
	if err := feishuRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func feishuStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
