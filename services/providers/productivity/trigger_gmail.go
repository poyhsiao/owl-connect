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

// GmailTriggerExecutor implements gmail.on_message_received.
type GmailTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewGmailTriggerExecutor() *GmailTriggerExecutor {
	executor := &GmailTriggerExecutor{client: http.DefaultClient, baseURL: gmailAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "gmail",
		TriggerID: "gmail.on_message_received",
		Read:      executor.read,
	}
	return executor
}

func (e *GmailTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type gmailConfig struct {
	includeDrafts       bool
	includeSpamAndTrash bool
	labelNamesOrIDs     []string
	maxMessagesPerPoll  int
	readStatus          string
	search              string
	sender              string
}

type gmailCheckpoint struct {
	historyID     string
	pageToken     string
	messageOffset *int
}

type gmailHistoryPage struct {
	history       []any
	historyID     string
	nextPageToken string
}

func gmailResolveConfig(config map[string]any) gmailConfig {
	includeDrafts, _ := config["includeDrafts"].(bool)
	includeSpamAndTrash, _ := config["includeSpamAndTrash"].(bool)
	readStatus, _ := config["readStatus"].(string)
	search, _ := config["search"].(string)
	sender, _ := config["sender"].(string)
	return gmailConfig{
		includeDrafts:       includeDrafts,
		includeSpamAndTrash: includeSpamAndTrash,
		labelNamesOrIDs:     triggerPollStringSlice(config["labelNamesOrIds"]),
		maxMessagesPerPoll:  triggerPollClampInt(config["maxMessagesPerPoll"], 25, 1, 100),
		readStatus:          readStatus,
		search:              strings.TrimSpace(search),
		sender:              strings.TrimSpace(sender),
	}
}

func (e *GmailTriggerExecutor) get(ctx context.Context, req contract.TriggerExecuteRequest, endpoint string, query url.Values) (triggerPollResponse, error) {
	response, err := triggerPollCall(ctx, e.client, e.baseURL, req.Credentials, "Gmail", http.MethodGet, endpoint, query, nil)
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("Gmail proxy request to " + endpoint + " failed.")
	}
	return response, nil
}

func gmailSuccess(response triggerPollResponse, operation string) error {
	if response.Status >= 200 && response.Status < 300 {
		return nil
	}
	if response.Status == http.StatusUnauthorized || response.Status == http.StatusForbidden {
		return triggerPollConnection("Gmail " + operation + " rejected the Connection.")
	}
	return triggerPollTransient(triggerPollMessage("Gmail %s failed with status %d.", operation, response.Status))
}

func gmailReadCheckpoint(value any) (gmailCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return gmailCheckpoint{}, triggerPollPermanent("Gmail checkpoint historyId is missing; recreate the Trigger.")
	}
	historyID, _ := object["historyId"].(string)
	if historyID == "" {
		return gmailCheckpoint{}, triggerPollPermanent("Gmail checkpoint historyId is missing; recreate the Trigger.")
	}
	pageToken, _ := object["pageToken"].(string)
	checkpoint := gmailCheckpoint{historyID: historyID, pageToken: pageToken}
	if object["messageOffset"] != nil {
		offset, ok := triggerPollInt(object["messageOffset"])
		if !ok || offset < 0 {
			return gmailCheckpoint{}, triggerPollPermanent("Gmail checkpoint messageOffset is invalid; recreate the Trigger.")
		}
		checkpoint.messageOffset = &offset
	}
	return checkpoint, nil
}

func gmailCheckpointMap(checkpoint gmailCheckpoint) map[string]any {
	out := map[string]any{"historyId": checkpoint.historyID}
	if checkpoint.pageToken != "" {
		out["pageToken"] = checkpoint.pageToken
	}
	if checkpoint.messageOffset != nil {
		out["messageOffset"] = *checkpoint.messageOffset
	}
	return out
}

func (e *GmailTriggerExecutor) profileHistoryID(ctx context.Context, req contract.TriggerExecuteRequest) (string, error) {
	response, err := e.get(ctx, req, "/users/me/profile", nil)
	if err != nil {
		return "", err
	}
	if err := gmailSuccess(response, "profile fetch"); err != nil {
		return "", err
	}
	object, _ := providers.TriggerMap(response.Data)
	historyID, _ := object["historyId"].(string)
	if historyID == "" {
		return "", triggerPollTransient("Gmail profile historyId is missing.")
	}
	return historyID, nil
}

func (e *GmailTriggerExecutor) labelIDs(ctx context.Context, req contract.TriggerExecuteRequest, configured []string) ([]string, error) {
	if len(configured) == 0 {
		return nil, nil
	}
	response, err := e.get(ctx, req, "/users/me/labels", nil)
	if err != nil {
		return nil, err
	}
	if err := gmailSuccess(response, "labels list"); err != nil {
		return nil, err
	}
	object, _ := providers.TriggerMap(response.Data)
	raw, _ := object["labels"].([]any)
	byID := make(map[string]bool, len(raw))
	byName := make(map[string]string, len(raw))
	for _, item := range raw {
		label, ok := providers.TriggerMap(item)
		if !ok {
			continue
		}
		id, _ := label["id"].(string)
		if id == "" {
			continue
		}
		byID[id] = true
		name, _ := label["name"].(string)
		if name != "" {
			byName[strings.ToLower(name)] = id
		}
	}
	seen := make(map[string]bool, len(configured))
	ids := make([]string, 0, len(configured))
	for _, configuredValue := range configured {
		id := ""
		if byID[configuredValue] {
			id = configuredValue
		} else {
			id = byName[strings.ToLower(configuredValue)]
		}
		if id == "" {
			return nil, triggerPollPermanent(`Gmail label "` + configuredValue + `" does not exist.`)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (e *GmailTriggerExecutor) listMessages(
	ctx context.Context,
	req contract.TriggerExecuteRequest,
	checkpoint gmailCheckpoint,
	labels []string,
	maxMessages int,
) ([]string, gmailHistoryPage, error) {
	query := url.Values{
		"historyTypes":   {"messageAdded"},
		"maxResults":     {strconv.Itoa(maxMessages)},
		"startHistoryId": {checkpoint.historyID},
	}
	if len(labels) > 0 {
		query.Set("labelId", labels[0])
	}
	if checkpoint.pageToken != "" {
		query.Set("pageToken", checkpoint.pageToken)
	}
	response, err := e.get(ctx, req, "/users/me/history", query)
	if err != nil {
		return nil, gmailHistoryPage{}, err
	}
	if response.Status == http.StatusNotFound {
		return nil, gmailHistoryPage{}, triggerPollPermanent("Gmail history checkpoint expired; recreate the Trigger.")
	}
	if err := gmailSuccess(response, "history list"); err != nil {
		return nil, gmailHistoryPage{}, err
	}
	object, _ := providers.TriggerMap(response.Data)
	page := gmailHistoryPage{
		history:       asArray(object["history"]),
		historyID:     stringValue(object["historyId"]),
		nextPageToken: stringValue(object["nextPageToken"]),
	}
	seen := make(map[string]bool)
	candidates := make([]string, 0)
	for _, item := range page.history {
		history, ok := providers.TriggerMap(item)
		if !ok {
			continue
		}
		for _, added := range asArray(history["messagesAdded"]) {
			entry, ok := providers.TriggerMap(added)
			if !ok {
				continue
			}
			message, _ := providers.TriggerMap(entry["message"])
			id := stringValue(message["id"])
			if id != "" && !seen[id] {
				seen[id] = true
				candidates = append(candidates, id)
			}
		}
	}
	return candidates, page, nil
}

func gmailNextCheckpoint(historyID string, page gmailHistoryPage) (gmailCheckpoint, bool, error) {
	// Gmail history.list ignores startHistoryId when pageToken is present.
	if page.nextPageToken != "" {
		return gmailCheckpoint{historyID: historyID, pageToken: page.nextPageToken}, true, nil
	}
	if page.historyID == "" {
		return gmailCheckpoint{}, false, triggerPollTransient("Gmail history response historyId is missing.")
	}
	return gmailCheckpoint{historyID: page.historyID}, false, nil
}

func (e *GmailTriggerExecutor) messageMetadata(ctx context.Context, req contract.TriggerExecuteRequest, id string) (map[string]any, bool, error) {
	response, err := e.get(ctx, req, "/users/me/messages/"+url.PathEscape(id), url.Values{"format": {"metadata"}})
	if err != nil {
		return nil, false, err
	}
	if response.Status == http.StatusNotFound {
		return nil, false, nil
	}
	if err := gmailSuccess(response, "message metadata fetch"); err != nil {
		return nil, false, err
	}
	object, ok := providers.TriggerMap(response.Data)
	return object, ok, nil
}

func gmailHeader(headers []any, name string) string {
	target := strings.ToLower(name)
	for _, item := range headers {
		header, ok := providers.TriggerMap(item)
		if !ok {
			continue
		}
		headerName, _ := header["name"].(string)
		if strings.ToLower(headerName) == target {
			value, _ := header["value"].(string)
			return value
		}
	}
	return ""
}

func gmailSearchQuery(config gmailConfig) string {
	var parts []string
	if config.search != "" {
		parts = append(parts, config.search)
	}
	sender := strings.TrimSpace(strings.ReplaceAll(config.sender, `"`, ""))
	if sender != "" {
		if strings.ContainsAny(sender, " \t\n") {
			parts = append(parts, `from:"`+sender+`"`)
		} else {
			parts = append(parts, "from:"+sender)
		}
	}
	return strings.Join(parts, " ")
}

func (e *GmailTriggerExecutor) matchesQuery(
	ctx context.Context,
	req contract.TriggerExecuteRequest,
	id string,
	message map[string]any,
	query string,
	includeSpamAndTrash bool,
) (bool, error) {
	payload, _ := providers.TriggerMap(message["payload"])
	headers := asArray(payload["headers"])
	messageID := strings.TrimSuffix(strings.TrimPrefix(gmailHeader(headers, "Message-ID"), "<"), ">")
	if messageID == "" {
		return false, nil
	}
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(messageID)
	params := url.Values{"q": {query + ` rfc822msgid:"` + escaped + `"`}}
	if includeSpamAndTrash {
		params.Set("includeSpamTrash", "true")
	}
	response, err := e.get(ctx, req, "/users/me/messages", params)
	if err != nil {
		return false, err
	}
	if err := gmailSuccess(response, "query match"); err != nil {
		return false, err
	}
	object, _ := providers.TriggerMap(response.Data)
	for _, item := range asArray(object["messages"]) {
		entry, ok := providers.TriggerMap(item)
		if ok && stringValue(entry["id"]) == id {
			return true, nil
		}
	}
	return false, nil
}

func (e *GmailTriggerExecutor) matches(
	ctx context.Context,
	req contract.TriggerExecuteRequest,
	id string,
	message map[string]any,
	config gmailConfig,
	labels []string,
) (bool, error) {
	messageLabels := toStringSlice(message["labelIds"])
	if containsString(messageLabels, "SENT") && !containsString(messageLabels, "INBOX") {
		return false, nil
	}
	if !config.includeSpamAndTrash && (containsString(messageLabels, "SPAM") || containsString(messageLabels, "TRASH")) {
		return false, nil
	}
	if !config.includeDrafts && containsString(messageLabels, "DRAFT") {
		return false, nil
	}
	if config.readStatus == "Unread" && !containsString(messageLabels, "UNREAD") {
		return false, nil
	}
	if config.readStatus == "Read" && containsString(messageLabels, "UNREAD") {
		return false, nil
	}
	for _, label := range labels {
		if !containsString(messageLabels, label) {
			return false, nil
		}
	}
	query := gmailSearchQuery(config)
	if query == "" {
		return true, nil
	}
	return e.matchesQuery(ctx, req, id, message, query, config.includeSpamAndTrash)
}

func gmailEvent(message map[string]any) map[string]any {
	payload, _ := providers.TriggerMap(message["payload"])
	headers := asArray(payload["headers"])
	id := stringValue(message["id"])
	historyID := message["historyId"]
	if historyID == nil {
		historyID = ""
	}
	return triggerPollEvent(id, map[string]any{
		"historyId":        historyID,
		"labelIds":         toStringSlice(message["labelIds"]),
		"messageId":        id,
		"messageTimestamp": gmailTimestamp(stringValue(message["internalDate"]), gmailHeader(headers, "Date")),
		"sender":           gmailHeader(headers, "From"),
		"subject":          gmailHeader(headers, "Subject"),
		"threadId":         stringValue(message["threadId"]),
		"to":               gmailHeader(headers, "To"),
	})
}

func gmailTimestamp(internalDate, fallback string) string {
	if internalDate != "" {
		if parsed, ok := triggerPollEpochMillis(internalDate); ok {
			return triggerPollISO(parsed)
		}
	}
	if parsed, ok := triggerPollTime(fallback); ok {
		return triggerPollISO(parsed)
	}
	return ""
}

func (e *GmailTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := gmailResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		historyID, err := e.profileHistoryID(ctx, req)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(map[string]any{"historyId": historyID}, nil, 0, false), nil
	}
	checkpoint, err := gmailReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	labels, err := e.labelIDs(ctx, req, config.labelNamesOrIDs)
	if err != nil {
		return nil, err
	}
	budget := min(config.maxMessagesPerPoll, maximumPollEventsPerPage)
	candidates, lastPage, err := e.listMessages(ctx, req, checkpoint, labels, budget)
	if err != nil {
		return nil, err
	}
	offset := 0
	if checkpoint.messageOffset != nil {
		offset = *checkpoint.messageOffset
	}
	if offset > len(candidates) {
		return nil, triggerPollPermanent("Gmail checkpoint messageOffset is out of range; recreate the Trigger.")
	}
	end := min(offset+budget, len(candidates))
	var nextCheckpoint map[string]any
	var hasMore bool
	if end < len(candidates) {
		nextCheckpoint = gmailCheckpointMap(gmailCheckpoint{
			historyID:     checkpoint.historyID,
			pageToken:     checkpoint.pageToken,
			messageOffset: &end,
		})
		hasMore = true
	} else {
		resolved, more, err := gmailNextCheckpoint(checkpoint.historyID, lastPage)
		if err != nil {
			return nil, err
		}
		nextCheckpoint = gmailCheckpointMap(resolved)
		hasMore = more
	}
	events := make([]map[string]any, 0, end-offset)
	filtered := 0
	for _, candidate := range candidates[offset:end] {
		message, found, err := e.messageMetadata(ctx, req, candidate)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		matched, err := e.matches(ctx, req, candidate, message, config, labels)
		if err != nil {
			return nil, err
		}
		if !matched {
			filtered++
			continue
		}
		events = append(events, gmailEvent(message))
	}
	return triggerPollOutputs(nextCheckpoint, events, filtered, hasMore), nil
}

func asArray(value any) []any {
	items, _ := value.([]any)
	return items
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func toStringSlice(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
