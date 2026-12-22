package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const agentMailAPIBaseURL = "https://api.agentmail.to"

// agentMailOperation describes one AgentMail REST operation from the reference.
type agentMailOperation struct {
	Name                   string
	Method                 string
	Path                   string
	PathParams             []string
	QueryParams            []string
	BodyFields             []string
	DeleteIDFields         []string
	NotFoundAsInvalidInput bool
}

var agentMailOperations = []agentMailOperation{
	{Name: "create_inbox", Method: http.MethodPost, Path: "/v0/inboxes", BodyFields: []string{"username", "domain", "display_name", "client_id", "metadata"}},
	{Name: "list_inboxes", Method: http.MethodGet, Path: "/v0/inboxes", QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "get_inbox", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}", PathParams: []string{"inbox_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_inbox", Method: http.MethodPatch, Path: "/v0/inboxes/{inbox_id}", PathParams: []string{"inbox_id"}, BodyFields: []string{"display_name", "metadata"}, NotFoundAsInvalidInput: true},
	{Name: "delete_inbox", Method: http.MethodDelete, Path: "/v0/inboxes/{inbox_id}", PathParams: []string{"inbox_id"}, DeleteIDFields: []string{"inbox_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_inbox_threads", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/threads", PathParams: []string{"inbox_id"}, QueryParams: []string{"limit", "page_token", "labels", "before", "after", "ascending", "include_spam", "include_blocked", "include_unauthenticated", "include_trash", "senders", "recipients", "subject"}},
	{Name: "search_inbox_threads", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/threads/search", PathParams: []string{"inbox_id"}, QueryParams: []string{"q", "limit", "page_token", "before", "after"}},
	{Name: "get_inbox_thread", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/threads/{thread_id}", PathParams: []string{"inbox_id", "thread_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_inbox_thread", Method: http.MethodPatch, Path: "/v0/inboxes/{inbox_id}/threads/{thread_id}", PathParams: []string{"inbox_id", "thread_id"}, BodyFields: []string{"add_labels", "remove_labels"}, NotFoundAsInvalidInput: true},
	{Name: "delete_inbox_thread", Method: http.MethodDelete, Path: "/v0/inboxes/{inbox_id}/threads/{thread_id}", PathParams: []string{"inbox_id", "thread_id"}, QueryParams: []string{"permanent"}, DeleteIDFields: []string{"inbox_id", "thread_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_inbox_thread_attachment", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/threads/{thread_id}/attachments/{attachment_id}", PathParams: []string{"inbox_id", "thread_id", "attachment_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_messages", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/messages", PathParams: []string{"inbox_id"}, QueryParams: []string{"limit", "page_token", "labels", "before", "after", "ascending", "include_spam", "include_blocked", "include_unauthenticated", "include_trash", "from", "to", "subject"}},
	{Name: "search_messages", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/messages/search", PathParams: []string{"inbox_id"}, QueryParams: []string{"q", "limit", "page_token", "before", "after"}},
	{Name: "get_message", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/messages/{message_id}", PathParams: []string{"inbox_id", "message_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_message", Method: http.MethodPatch, Path: "/v0/inboxes/{inbox_id}/messages/{message_id}", PathParams: []string{"inbox_id", "message_id"}, BodyFields: []string{"add_labels", "remove_labels"}, NotFoundAsInvalidInput: true},
	{Name: "batch_get_messages", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/messages/batch-get", PathParams: []string{"inbox_id"}, BodyFields: []string{"message_ids"}},
	{Name: "get_message_attachment", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/messages/{message_id}/attachments/{attachment_id}", PathParams: []string{"inbox_id", "message_id", "attachment_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_raw_message", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/messages/{message_id}/raw", PathParams: []string{"inbox_id", "message_id"}, NotFoundAsInvalidInput: true},
	{Name: "send_message", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/messages/send", PathParams: []string{"inbox_id"}, BodyFields: []string{"labels", "reply_to", "to", "cc", "bcc", "subject", "text", "html", "attachments", "headers"}},
	{Name: "reply_to_message", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/messages/{message_id}/reply", PathParams: []string{"inbox_id", "message_id"}, BodyFields: []string{"labels", "reply_to", "to", "cc", "bcc", "reply_all", "text", "html", "attachments", "headers"}, NotFoundAsInvalidInput: true},
	{Name: "reply_all_message", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/messages/{message_id}/reply-all", PathParams: []string{"inbox_id", "message_id"}, BodyFields: []string{"labels", "reply_to", "text", "html", "attachments", "headers"}, NotFoundAsInvalidInput: true},
	{Name: "forward_message", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/messages/{message_id}/forward", PathParams: []string{"inbox_id", "message_id"}, BodyFields: []string{"labels", "reply_to", "to", "cc", "bcc", "subject", "text", "html", "attachments", "headers"}, NotFoundAsInvalidInput: true},
	{Name: "list_drafts", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/drafts", PathParams: []string{"inbox_id"}, QueryParams: []string{"limit", "page_token", "labels", "before", "after", "ascending"}},
	{Name: "create_draft", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/drafts", PathParams: []string{"inbox_id"}, BodyFields: []string{"labels", "reply_to", "to", "cc", "bcc", "subject", "text", "html", "attachments", "in_reply_to", "send_at", "client_id"}},
	{Name: "get_draft", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/drafts/{draft_id}", PathParams: []string{"inbox_id", "draft_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_draft", Method: http.MethodPatch, Path: "/v0/inboxes/{inbox_id}/drafts/{draft_id}", PathParams: []string{"inbox_id", "draft_id"}, BodyFields: []string{"reply_to", "to", "cc", "bcc", "subject", "text", "html", "send_at"}, NotFoundAsInvalidInput: true},
	{Name: "delete_draft", Method: http.MethodDelete, Path: "/v0/inboxes/{inbox_id}/drafts/{draft_id}", PathParams: []string{"inbox_id", "draft_id"}, DeleteIDFields: []string{"inbox_id", "draft_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_draft_attachment", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/drafts/{draft_id}/attachments/{attachment_id}", PathParams: []string{"inbox_id", "draft_id", "attachment_id"}, NotFoundAsInvalidInput: true},
	{Name: "send_draft", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/drafts/{draft_id}/send", PathParams: []string{"inbox_id", "draft_id"}, BodyFields: []string{"add_labels", "remove_labels"}, NotFoundAsInvalidInput: true},
	{Name: "list_inbox_list_entries", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/lists/{direction}/{type}", PathParams: []string{"inbox_id", "direction", "type"}, QueryParams: []string{"limit", "page_token"}},
	{Name: "create_inbox_list_entry", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/lists/{direction}/{type}", PathParams: []string{"inbox_id", "direction", "type"}, BodyFields: []string{"entry", "reason"}},
	{Name: "get_inbox_list_entry", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/lists/{direction}/{type}/{entry}", PathParams: []string{"inbox_id", "direction", "type", "entry"}, NotFoundAsInvalidInput: true},
	{Name: "delete_inbox_list_entry", Method: http.MethodDelete, Path: "/v0/inboxes/{inbox_id}/lists/{direction}/{type}/{entry}", PathParams: []string{"inbox_id", "direction", "type", "entry"}, DeleteIDFields: []string{"inbox_id", "direction", "type", "entry"}, NotFoundAsInvalidInput: true},
	{Name: "query_inbox_metrics", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/metrics", PathParams: []string{"inbox_id"}, QueryParams: []string{"event_types", "start", "end", "period", "limit", "descending"}},
	{Name: "list_inbox_events", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/events", PathParams: []string{"inbox_id"}, QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "list_inbox_api_keys", Method: http.MethodGet, Path: "/v0/inboxes/{inbox_id}/api-keys", PathParams: []string{"inbox_id"}, QueryParams: []string{"limit", "page_token"}},
	{Name: "create_inbox_api_key", Method: http.MethodPost, Path: "/v0/inboxes/{inbox_id}/api-keys", PathParams: []string{"inbox_id"}, BodyFields: []string{"name", "permissions"}},
	{Name: "delete_inbox_api_key", Method: http.MethodDelete, Path: "/v0/inboxes/{inbox_id}/api-keys/{api_key_id}", PathParams: []string{"inbox_id", "api_key_id"}, DeleteIDFields: []string{"inbox_id", "api_key_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_threads", Method: http.MethodGet, Path: "/v0/threads", QueryParams: []string{"limit", "page_token", "labels", "before", "after", "ascending", "include_spam", "include_blocked", "include_unauthenticated", "include_trash", "senders", "recipients", "subject"}},
	{Name: "search_threads", Method: http.MethodGet, Path: "/v0/threads/search", QueryParams: []string{"q", "limit", "page_token", "before", "after"}},
	{Name: "get_thread", Method: http.MethodGet, Path: "/v0/threads/{thread_id}", PathParams: []string{"thread_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_thread", Method: http.MethodPatch, Path: "/v0/threads/{thread_id}", PathParams: []string{"thread_id"}, BodyFields: []string{"add_labels", "remove_labels"}, NotFoundAsInvalidInput: true},
	{Name: "delete_thread", Method: http.MethodDelete, Path: "/v0/threads/{thread_id}", PathParams: []string{"thread_id"}, QueryParams: []string{"permanent"}, DeleteIDFields: []string{"thread_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_thread_attachment", Method: http.MethodGet, Path: "/v0/threads/{thread_id}/attachments/{attachment_id}", PathParams: []string{"thread_id", "attachment_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_global_drafts", Method: http.MethodGet, Path: "/v0/drafts", QueryParams: []string{"limit", "page_token", "labels", "before", "after", "ascending"}},
	{Name: "get_global_draft", Method: http.MethodGet, Path: "/v0/drafts/{draft_id}", PathParams: []string{"draft_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_global_draft_attachment", Method: http.MethodGet, Path: "/v0/drafts/{draft_id}/attachments/{attachment_id}", PathParams: []string{"draft_id", "attachment_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_webhooks", Method: http.MethodGet, Path: "/v0/webhooks", QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "create_webhook", Method: http.MethodPost, Path: "/v0/webhooks", BodyFields: []string{"url", "event_types", "pod_ids", "inbox_ids", "client_id"}},
	{Name: "get_webhook", Method: http.MethodGet, Path: "/v0/webhooks/{webhook_id}", PathParams: []string{"webhook_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_webhook", Method: http.MethodPatch, Path: "/v0/webhooks/{webhook_id}", PathParams: []string{"webhook_id"}, BodyFields: []string{"add_inbox_ids", "remove_inbox_ids", "add_pod_ids", "remove_pod_ids", "event_types"}, NotFoundAsInvalidInput: true},
	{Name: "delete_webhook", Method: http.MethodDelete, Path: "/v0/webhooks/{webhook_id}", PathParams: []string{"webhook_id"}, DeleteIDFields: []string{"webhook_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_domains", Method: http.MethodGet, Path: "/v0/domains", QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "create_domain", Method: http.MethodPost, Path: "/v0/domains", BodyFields: []string{"domain", "feedback_enabled"}},
	{Name: "get_domain", Method: http.MethodGet, Path: "/v0/domains/{domain_id}", PathParams: []string{"domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_domain", Method: http.MethodPatch, Path: "/v0/domains/{domain_id}", PathParams: []string{"domain_id"}, BodyFields: []string{"feedback_enabled"}, NotFoundAsInvalidInput: true},
	{Name: "delete_domain", Method: http.MethodDelete, Path: "/v0/domains/{domain_id}", PathParams: []string{"domain_id"}, DeleteIDFields: []string{"domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_domain_zone_file", Method: http.MethodGet, Path: "/v0/domains/{domain_id}/zone-file", PathParams: []string{"domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "verify_domain", Method: http.MethodPost, Path: "/v0/domains/{domain_id}/verify", PathParams: []string{"domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_list_entries", Method: http.MethodGet, Path: "/v0/lists/{direction}/{type}", PathParams: []string{"direction", "type"}, QueryParams: []string{"limit", "page_token"}},
	{Name: "create_list_entry", Method: http.MethodPost, Path: "/v0/lists/{direction}/{type}", PathParams: []string{"direction", "type"}, BodyFields: []string{"entry", "reason"}},
	{Name: "get_list_entry", Method: http.MethodGet, Path: "/v0/lists/{direction}/{type}/{entry}", PathParams: []string{"direction", "type", "entry"}, NotFoundAsInvalidInput: true},
	{Name: "delete_list_entry", Method: http.MethodDelete, Path: "/v0/lists/{direction}/{type}/{entry}", PathParams: []string{"direction", "type", "entry"}, DeleteIDFields: []string{"direction", "type", "entry"}, NotFoundAsInvalidInput: true},
	{Name: "query_metrics", Method: http.MethodGet, Path: "/v0/metrics", QueryParams: []string{"event_types", "start", "end", "period", "limit", "descending"}},
	{Name: "list_api_keys", Method: http.MethodGet, Path: "/v0/api-keys", QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "create_api_key", Method: http.MethodPost, Path: "/v0/api-keys", BodyFields: []string{"name", "permissions"}},
	{Name: "delete_api_key", Method: http.MethodDelete, Path: "/v0/api-keys/{api_key_id}", PathParams: []string{"api_key_id"}, DeleteIDFields: []string{"api_key_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_pods", Method: http.MethodGet, Path: "/v0/pods", QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "create_pod", Method: http.MethodPost, Path: "/v0/pods", BodyFields: []string{"name", "client_id"}},
	{Name: "get_pod", Method: http.MethodGet, Path: "/v0/pods/{pod_id}", PathParams: []string{"pod_id"}, NotFoundAsInvalidInput: true},
	{Name: "delete_pod", Method: http.MethodDelete, Path: "/v0/pods/{pod_id}", PathParams: []string{"pod_id"}, DeleteIDFields: []string{"pod_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_pod_inboxes", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/inboxes", PathParams: []string{"pod_id"}, QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "create_pod_inbox", Method: http.MethodPost, Path: "/v0/pods/{pod_id}/inboxes", PathParams: []string{"pod_id"}, BodyFields: []string{"username", "domain", "display_name", "client_id", "metadata"}},
	{Name: "get_pod_inbox", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/inboxes/{inbox_id}", PathParams: []string{"pod_id", "inbox_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_pod_inbox", Method: http.MethodPatch, Path: "/v0/pods/{pod_id}/inboxes/{inbox_id}", PathParams: []string{"pod_id", "inbox_id"}, BodyFields: []string{"display_name", "metadata"}, NotFoundAsInvalidInput: true},
	{Name: "delete_pod_inbox", Method: http.MethodDelete, Path: "/v0/pods/{pod_id}/inboxes/{inbox_id}", PathParams: []string{"pod_id", "inbox_id"}, DeleteIDFields: []string{"pod_id", "inbox_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_pod_threads", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/threads", PathParams: []string{"pod_id"}, QueryParams: []string{"limit", "page_token", "labels", "before", "after", "ascending", "include_spam", "include_blocked", "include_unauthenticated", "include_trash", "senders", "recipients", "subject"}},
	{Name: "search_pod_threads", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/threads/search", PathParams: []string{"pod_id"}, QueryParams: []string{"q", "limit", "page_token", "before", "after"}},
	{Name: "get_pod_thread", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/threads/{thread_id}", PathParams: []string{"pod_id", "thread_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_pod_thread", Method: http.MethodPatch, Path: "/v0/pods/{pod_id}/threads/{thread_id}", PathParams: []string{"pod_id", "thread_id"}, BodyFields: []string{"add_labels", "remove_labels"}, NotFoundAsInvalidInput: true},
	{Name: "delete_pod_thread", Method: http.MethodDelete, Path: "/v0/pods/{pod_id}/threads/{thread_id}", PathParams: []string{"pod_id", "thread_id"}, QueryParams: []string{"permanent"}, DeleteIDFields: []string{"pod_id", "thread_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_pod_thread_attachment", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/threads/{thread_id}/attachments/{attachment_id}", PathParams: []string{"pod_id", "thread_id", "attachment_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_pod_drafts", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/drafts", PathParams: []string{"pod_id"}, QueryParams: []string{"limit", "page_token", "labels", "before", "after", "ascending"}},
	{Name: "get_pod_draft", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/drafts/{draft_id}", PathParams: []string{"pod_id", "draft_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_pod_draft_attachment", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/drafts/{draft_id}/attachments/{attachment_id}", PathParams: []string{"pod_id", "draft_id", "attachment_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_pod_domains", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/domains", PathParams: []string{"pod_id"}, QueryParams: []string{"limit", "page_token", "ascending"}},
	{Name: "create_pod_domain", Method: http.MethodPost, Path: "/v0/pods/{pod_id}/domains", PathParams: []string{"pod_id"}, BodyFields: []string{"domain", "feedback_enabled"}},
	{Name: "get_pod_domain", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/domains/{domain_id}", PathParams: []string{"pod_id", "domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "update_pod_domain", Method: http.MethodPatch, Path: "/v0/pods/{pod_id}/domains/{domain_id}", PathParams: []string{"pod_id", "domain_id"}, BodyFields: []string{"feedback_enabled"}, NotFoundAsInvalidInput: true},
	{Name: "delete_pod_domain", Method: http.MethodDelete, Path: "/v0/pods/{pod_id}/domains/{domain_id}", PathParams: []string{"pod_id", "domain_id"}, DeleteIDFields: []string{"pod_id", "domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_pod_domain_zone_file", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/domains/{domain_id}/zone-file", PathParams: []string{"pod_id", "domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "verify_pod_domain", Method: http.MethodPost, Path: "/v0/pods/{pod_id}/domains/{domain_id}/verify", PathParams: []string{"pod_id", "domain_id"}, NotFoundAsInvalidInput: true},
	{Name: "list_pod_list_entries", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/lists/{direction}/{type}", PathParams: []string{"pod_id", "direction", "type"}, QueryParams: []string{"limit", "page_token"}},
	{Name: "create_pod_list_entry", Method: http.MethodPost, Path: "/v0/pods/{pod_id}/lists/{direction}/{type}", PathParams: []string{"pod_id", "direction", "type"}, BodyFields: []string{"entry", "reason"}},
	{Name: "get_pod_list_entry", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/lists/{direction}/{type}/{entry}", PathParams: []string{"pod_id", "direction", "type", "entry"}, NotFoundAsInvalidInput: true},
	{Name: "delete_pod_list_entry", Method: http.MethodDelete, Path: "/v0/pods/{pod_id}/lists/{direction}/{type}/{entry}", PathParams: []string{"pod_id", "direction", "type", "entry"}, DeleteIDFields: []string{"pod_id", "direction", "type", "entry"}, NotFoundAsInvalidInput: true},
	{Name: "query_pod_metrics", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/metrics", PathParams: []string{"pod_id"}, QueryParams: []string{"event_types", "start", "end", "period", "limit", "descending"}},
	{Name: "list_pod_api_keys", Method: http.MethodGet, Path: "/v0/pods/{pod_id}/api-keys", PathParams: []string{"pod_id"}, QueryParams: []string{"limit", "page_token"}},
	{Name: "create_pod_api_key", Method: http.MethodPost, Path: "/v0/pods/{pod_id}/api-keys", PathParams: []string{"pod_id"}, BodyFields: []string{"name", "permissions"}},
	{Name: "delete_pod_api_key", Method: http.MethodDelete, Path: "/v0/pods/{pod_id}/api-keys/{api_key_id}", PathParams: []string{"pod_id", "api_key_id"}, DeleteIDFields: []string{"pod_id", "api_key_id"}, NotFoundAsInvalidInput: true},
	{Name: "get_organization", Method: http.MethodGet, Path: "/v0/organizations"},
	{Name: "who_am_i", Method: http.MethodGet, Path: "/v0/auth/me"},
}

var agentMailOperationsByName = func() map[string]agentMailOperation {
	operations := make(map[string]agentMailOperation, len(agentMailOperations))
	for _, operation := range agentMailOperations {
		operations[operation.Name] = operation
	}

	return operations
}()

// agentMailExecutor implements the AgentMail mailbox, message, draft, domain,
// webhook, list entry, metrics, API key and pod actions, the inbox identity
// query, and the AgentMail proxy.
type agentMailExecutor struct {
	client *http.Client
	apiURL string
}

func NewAgentMailExecutor() *agentMailExecutor {
	return &agentMailExecutor{client: http.DefaultClient, apiURL: agentMailAPIBaseURL}
}

func (e *agentMailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name, ok := strings.CutPrefix(req.ActionID, "agent_mail.")
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	operation, ok := agentMailOperationsByName[name]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AgentMail", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	path, err := agentMailOperationPath(operation, req.Input)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if (operation.Method == http.MethodPost || operation.Method == http.MethodPatch) && operation.BodyFields != nil {
		body = agentMailFields(operation.BodyFields, req.Input)
	}
	payload, err := e.request(ctx, auth.HeaderValue, secret, operation.Method, path, agentMailQuery(operation.QueryParams, req.Input), body, false, operation.NotFoundAsInvalidInput)
	if err != nil {
		return nil, err
	}
	if operation.Method == http.MethodDelete {
		fields := operation.DeleteIDFields
		if fields == nil {
			fields = operation.PathParams
		}
		output := agentMailFields(fields, req.Input)
		output["deleted"] = true

		return output, nil
	}

	return payload, nil
}

// QueryIdentity lists one inbox to prove the API key works.
func (e *agentMailExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "AgentMail", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	_, err = e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/v0/inboxes", url.Values{"limit": {"1"}}, nil, true, false)
	if err != nil {
		return "", err
	}

	return "agent_mail:api_key", nil
}

func agentMailOperationPath(operation agentMailOperation, input map[string]any) (string, error) {
	path := operation.Path
	for _, field := range operation.PathParams {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return "", err
		}
		path = strings.ReplaceAll(path, "{"+field+"}", agentMailEncodePathSegment(strings.TrimSpace(value)))
	}

	return path, nil
}

// agentMailFields copies present input fields, keeping explicit nulls, the way
// the reference compacts only undefined values.
func agentMailFields(fields []string, input map[string]any) map[string]any {
	output := make(map[string]any, len(fields))
	for _, field := range fields {
		if value, ok := input[field]; ok {
			output[field] = value
		}
	}

	return output
}

func agentMailQuery(fields []string, input map[string]any) url.Values {
	query := url.Values{}
	for _, field := range fields {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		switch items := value.(type) {
		case []any:
			for _, item := range items {
				if text, ok := item.(string); ok && text != "" {
					query.Add(field, text)
				}
			}
		case []string:
			for _, text := range items {
				if text != "" {
					query.Add(field, text)
				}
			}
		default:
			query.Set(field, agentMailQueryValue(value))
		}
	}

	return query
}

// agentMailQueryValue renders a scalar like JavaScript's String().
func agentMailQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

func (e *agentMailExecutor) request(ctx context.Context, authorization, secret, method, path string, query url.Values, body map[string]any, validate, notFoundAsInvalidInput bool) (map[string]any, error) {
	target := strings.TrimRight(e.apiURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": authorization},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := agentMailPayload(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(agentMailErrorMessage(payload, status), secret)
		switch {
		case status == http.StatusUnauthorized && validate:
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		case status == http.StatusNotFound && notFoundAsInvalidInput:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AgentMail returned a non-object response")
	}

	return record, nil
}

func agentMailPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AgentMail returned invalid JSON")
	}

	return payload, nil
}

func agentMailErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("AgentMail request failed with status %d", status)
}

// agentMailEncodePathSegment mirrors JavaScript encodeURIComponent, which the
// reference uses for path parameters.
func agentMailEncodePathSegment(value string) string {
	const unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()"
	var builder strings.Builder
	for index := 0; index < len(value); index++ {
		character := value[index]
		if strings.IndexByte(unreserved, character) >= 0 {
			builder.WriteByte(character)

			continue
		}
		fmt.Fprintf(&builder, "%%%02X", character)
	}

	return builder.String()
}

type agentMailProxy struct {
	executor *agentMailExecutor
}

func NewAgentMailProxy() *agentMailProxy {
	return &agentMailProxy{executor: NewAgentMailExecutor()}
}

// Proxy forwards a caller request to AgentMail with the API key as a bearer token.
func (p *agentMailProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "AgentMail")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AgentMail Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{"Authorization": "Bearer " + apiKey, "accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
