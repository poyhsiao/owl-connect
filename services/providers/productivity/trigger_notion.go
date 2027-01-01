package productivity

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const notionTriggerVersion = "2026-03-11"

// NotionTriggerExecutor implements notion.on_database_page_event.
type NotionTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewNotionTriggerExecutor() *NotionTriggerExecutor {
	executor := &NotionTriggerExecutor{client: http.DefaultClient, baseURL: notionAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "notion",
		TriggerID: "notion.on_database_page_event",
		Read:      executor.read,
	}
	return executor
}

func (e *NotionTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type notionTriggerConfig struct {
	dataSourceID      string
	databaseID        string
	events            []string
	includeProperties bool
	maxItemsPerPoll   int
}

type notionTriggerCheckpoint struct {
	cursorField    string
	dataSourceID   string
	since          string
	sinceExclusive bool
	sinceOnly      bool
	startCursor    string
	target         string
}

func notionTriggerResolveConfig(config map[string]any) notionTriggerConfig {
	dataSourceID, _ := config["dataSourceId"].(string)
	databaseID, _ := config["databaseId"].(string)
	includeProperties, _ := config["includeProperties"].(bool)
	seen := make(map[string]bool)
	events := make([]string, 0)
	for _, event := range triggerPollStringSlice(config["events"]) {
		if !seen[event] {
			seen[event] = true
			events = append(events, event)
		}
	}
	return notionTriggerConfig{
		dataSourceID:      dataSourceID,
		databaseID:        databaseID,
		events:            events,
		includeProperties: includeProperties,
		maxItemsPerPoll:   triggerPollClampInt(config["maxItemsPerPoll"], 25, 1, 100),
	}
}

func notionTriggerTarget(config notionTriggerConfig) string {
	return config.databaseID + "|" + config.dataSourceID
}

func notionTriggerCursorField(events []string) string {
	if len(events) == 1 && events[0] == "page_added" {
		return "created_time"
	}
	return "last_edited_time"
}

func notionTriggerReadCheckpoint(value any) (notionTriggerCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return notionTriggerCheckpoint{}, triggerPollPermanent("Notion checkpoint is invalid; recreate the Trigger.")
	}
	dataSourceID, _ := object["dataSourceId"].(string)
	cursorField, _ := object["cursorField"].(string)
	since, _ := object["since"].(string)
	if dataSourceID == "" || (cursorField != "created_time" && cursorField != "last_edited_time") || since == "" {
		return notionTriggerCheckpoint{}, triggerPollPermanent("Notion checkpoint is invalid; recreate the Trigger.")
	}
	target, _ := object["target"].(string)
	startCursor, _ := object["startCursor"].(string)
	sinceExclusive, _ := object["sinceExclusive"].(bool)
	sinceOnly, _ := object["sinceOnly"].(bool)
	return notionTriggerCheckpoint{
		cursorField: cursorField, dataSourceID: dataSourceID, since: since,
		sinceExclusive: sinceExclusive, sinceOnly: sinceOnly, startCursor: startCursor, target: target,
	}, nil
}

func notionTriggerCheckpointMap(checkpoint notionTriggerCheckpoint) map[string]any {
	out := map[string]any{
		"cursorField":  checkpoint.cursorField,
		"dataSourceId": checkpoint.dataSourceID,
		"since":        checkpoint.since,
		"target":       checkpoint.target,
	}
	if checkpoint.sinceExclusive {
		out["sinceExclusive"] = true
	}
	if checkpoint.sinceOnly {
		out["sinceOnly"] = true
	}
	if checkpoint.startCursor != "" {
		out["startCursor"] = checkpoint.startCursor
	}
	return out
}

func notionTriggerAlignField(checkpoint notionTriggerCheckpoint, field string) notionTriggerCheckpoint {
	if checkpoint.cursorField == field {
		return checkpoint
	}
	return notionTriggerCheckpoint{
		cursorField: field, dataSourceID: checkpoint.dataSourceID,
		since: checkpoint.since, target: checkpoint.target,
	}
}

func (e *NotionTriggerExecutor) request(ctx context.Context, req contract.TriggerExecuteRequest, method, endpoint string, body any) (triggerPollResponse, error) {
	response, err := triggerPollCallWithHeaders(ctx, e.client, e.baseURL, req.Credentials, "Notion", method, endpoint, nil, body, map[string]string{"notion-version": notionTriggerVersion})
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("Notion proxy request to " + endpoint + " failed.")
	}
	return response, nil
}

func notionTriggerSuccess(response triggerPollResponse, operation string) error {
	switch {
	case response.Status >= 200 && response.Status < 300:
		return nil
	case response.Status == http.StatusUnauthorized || response.Status == http.StatusForbidden:
		return triggerPollConnection("Notion " + operation + " rejected the Connection.")
	case response.Status == http.StatusNotFound:
		return triggerPollPermanent("The Notion target was not found or is not shared with the Connection.")
	case response.Status == http.StatusBadRequest:
		return triggerPollPermanent("Notion " + operation + " rejected the configuration.")
	}
	return triggerPollTransient(triggerPollMessage("Notion %s failed with status %d.", operation, response.Status))
}

func notionTriggerNormalizeID(value string) string {
	return strings.ToLower(strings.ReplaceAll(value, "-", ""))
}

func notionTriggerSlice(value string, start, end int) string {
	if start >= len(value) {
		return ""
	}
	if end > len(value) {
		end = len(value)
	}
	return value[start:end]
}

func notionTriggerCanonicalID(value string) string {
	hexID := notionTriggerNormalizeID(value)
	return strings.Join([]string{
		notionTriggerSlice(hexID, 0, 8), notionTriggerSlice(hexID, 8, 12),
		notionTriggerSlice(hexID, 12, 16), notionTriggerSlice(hexID, 16, 20), notionTriggerSlice(hexID, 20, len(hexID)),
	}, "-")
}

func (e *NotionTriggerExecutor) resolveDataSource(ctx context.Context, req contract.TriggerExecuteRequest, config notionTriggerConfig) (string, error) {
	endpoint := "/databases/" + url.PathEscape(config.databaseID)
	response, err := e.request(ctx, req, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	if err := notionTriggerSuccess(response, "database resolve"); err != nil {
		return "", err
	}
	object, _ := providers.TriggerMap(response.Data)
	candidates := make([]string, 0)
	if raw, ok := object["data_sources"].([]any); ok {
		for _, item := range raw {
			entry, _ := providers.TriggerMap(item)
			if id, ok := entry["id"].(string); ok && id != "" {
				candidates = append(candidates, id)
			}
		}
	}
	if config.dataSourceID != "" {
		wanted := notionTriggerNormalizeID(config.dataSourceID)
		for _, candidate := range candidates {
			if notionTriggerNormalizeID(candidate) == wanted {
				return candidate, nil
			}
		}
		return "", triggerPollPermanent("The Notion data source does not belong to the configured database.")
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if len(candidates) == 0 {
		return "", triggerPollPermanent("The Notion database has no data sources.")
	}
	return "", triggerPollPermanent("The Notion database has multiple data sources; configure dataSourceId.")
}

func (e *NotionTriggerExecutor) seed(ctx context.Context, req contract.TriggerExecuteRequest, config notionTriggerConfig) (map[string]any, error) {
	dataSourceID, err := e.resolveDataSource(ctx, req, config)
	if err != nil {
		return nil, err
	}
	field := notionTriggerCursorField(config.events)
	body := map[string]any{
		"page_size": 1,
		"sorts":     []any{map[string]any{"direction": "ascending", "timestamp": field}},
	}
	endpoint := "/data_sources/" + url.PathEscape(dataSourceID) + "/query"
	response, err := e.request(ctx, req, http.MethodPost, endpoint, body)
	if err != nil {
		return nil, err
	}
	if err := notionTriggerSuccess(response, "seed probe query"); err != nil {
		return nil, err
	}
	// The seed watermark must not be in the future: a ceiled boundary would
	// permanently skip pages created between seeding and that boundary.
	checkpoint := notionTriggerCheckpoint{
		cursorField: field, dataSourceID: dataSourceID,
		since: triggerPollISO(providers.TriggerNow(req)), target: notionTriggerTarget(config),
	}
	return notionTriggerCheckpointMap(checkpoint), nil
}

func notionTriggerQueryBody(checkpoint notionTriggerCheckpoint, budget int, startCursor string) map[string]any {
	field := checkpoint.cursorField
	var filter map[string]any
	if checkpoint.sinceOnly {
		first := map[string]any{field: map[string]any{"on_or_after": checkpoint.since}, "timestamp": field}
		second := map[string]any{field: map[string]any{"on_or_before": checkpoint.since}, "timestamp": field}
		filter = map[string]any{"and": []any{first, second}}
	} else {
		operator := "on_or_after"
		if checkpoint.sinceExclusive {
			operator = "after"
		}
		filter = map[string]any{field: map[string]any{operator: checkpoint.since}, "timestamp": field}
	}
	body := map[string]any{
		"filter":    filter,
		"page_size": min(100, budget),
		"sorts":     []any{map[string]any{"direction": "ascending", "timestamp": field}},
	}
	if startCursor != "" {
		body["start_cursor"] = startCursor
	}
	return body
}

func notionTriggerClassify(page map[string]any, checkpoint notionTriggerCheckpoint) string {
	created, _ := page["created_time"].(string)
	lastEdited, _ := page["last_edited_time"].(string)
	createdISO, createdOK := triggerPollInstant(created)
	editedISO, editedOK := triggerPollInstant(lastEdited)
	// Rows selected by the created_time cursor that were created inside the
	// checkpoint window are page_added even if edited before the poll. Rows
	// created before the boundary keep the normal created/edited rule.
	if checkpoint.cursorField == "created_time" {
		createdTime, createdParsed := triggerPollTime(created)
		sinceTime, sinceParsed := triggerPollTime(checkpoint.since)
		if createdParsed && sinceParsed {
			qualifies := createdTime.After(sinceTime)
			if !checkpoint.sinceExclusive {
				qualifies = !createdTime.Before(sinceTime)
			}
			if qualifies {
				return "page_added"
			}
		}
	}
	if createdOK == editedOK && (!createdOK || createdISO == editedISO) {
		return "page_added"
	}
	return "page_updated"
}

func notionTriggerTitle(properties map[string]any) string {
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		property, ok := providers.TriggerMap(properties[key])
		if !ok {
			continue
		}
		if property["type"] != "title" {
			continue
		}
		parts, ok := property["title"].([]any)
		if !ok {
			continue
		}
		var sb strings.Builder
		for _, part := range parts {
			entry, _ := providers.TriggerMap(part)
			if text, ok := entry["plain_text"].(string); ok {
				sb.WriteString(text)
			}
		}
		return sb.String()
	}
	return ""
}

func notionTriggerByID(value any) map[string]any {
	entry, _ := providers.TriggerMap(value)
	return map[string]any{"id": stringValue(entry["id"])}
}

func notionTriggerEvent(page map[string]any, kind string, config notionTriggerConfig, checkpoint notionTriggerCheckpoint) map[string]any {
	id := stringValue(page["id"])
	properties, _ := providers.TriggerMap(page["properties"])
	if properties == nil {
		properties = map[string]any{}
	}
	dedupeKey := ""
	if kind == "page_added" {
		dedupeKey = "added:" + id
	} else {
		lastEdited, _ := page["last_edited_time"].(string)
		detail, ok := triggerPollInstant(lastEdited)
		if !ok {
			detail = lastEdited
		}
		dedupeKey = "updated:" + id + ":" + detail
	}
	payload := map[string]any{
		"createdBy":      notionTriggerByID(page["created_by"]),
		"createdTime":    stringValue(page["created_time"]),
		"dataSourceId":   checkpoint.dataSourceID,
		"databaseId":     notionTriggerCanonicalID(config.databaseID),
		"event":          kind,
		"lastEditedBy":   notionTriggerByID(page["last_edited_by"]),
		"lastEditedTime": stringValue(page["last_edited_time"]),
		"pageId":         id,
		"title":          notionTriggerTitle(properties),
		"url":            stringValue(page["url"]),
	}
	if config.includeProperties {
		payload["properties"] = properties
	}
	return triggerPollEvent(dedupeKey, payload)
}

func notionTriggerLater(current string, hasCurrent bool, candidate string) (string, bool) {
	candidateTime, ok := triggerPollTime(candidate)
	if !ok || candidate == "" {
		return current, hasCurrent
	}
	if !hasCurrent {
		return candidate, true
	}
	currentTime, currentOK := triggerPollTime(current)
	if !currentOK || candidateTime.After(currentTime) || candidateTime.Equal(currentTime) {
		return candidate, true
	}
	return current, hasCurrent
}

func notionTriggerAfter(left, right string) bool {
	leftTime, leftOK := triggerPollTime(left)
	rightTime, rightOK := triggerPollTime(right)
	return leftOK && rightOK && leftTime.After(rightTime)
}

type notionTriggerAdvance struct {
	since          string
	sinceExclusive bool
	sinceOnly      bool
}

func notionTriggerAdvanceCheckpoint(checkpoint notionTriggerCheckpoint, ending, newest string, hasNewest bool, now time.Time) notionTriggerAdvance {
	pinned := notionTriggerAdvance{since: checkpoint.since, sinceExclusive: checkpoint.sinceExclusive, sinceOnly: checkpoint.sinceOnly}
	closed := false
	if parsed, ok := triggerPollTime(checkpoint.since); ok {
		closed = !parsed.Add(60 * time.Second).After(now)
	}
	escaped := pinned
	if closed {
		escaped = notionTriggerAdvance{since: checkpoint.since, sinceExclusive: true}
	}
	if ending == "complete" && hasNewest && notionTriggerAfter(newest, checkpoint.since) {
		return notionTriggerAdvance{since: newest}
	}
	switch ending {
	case "restarted":
		return pinned
	case "complete":
		if checkpoint.sinceOnly || hasNewest {
			return escaped
		}
		return pinned
	}
	if !hasNewest {
		return pinned
	}
	if checkpoint.sinceOnly {
		// An incomplete drain may not have read every row at this timestamp;
		// keep the inclusive pinned boundary until a complete drain escapes.
		return pinned
	}
	return notionTriggerAdvance{since: checkpoint.since, sinceOnly: true}
}

func (e *NotionTriggerExecutor) drain(ctx context.Context, req contract.TriggerExecuteRequest, config notionTriggerConfig, checkpoint notionTriggerCheckpoint) (any, error) {
	events := make([]map[string]any, 0)
	filtered := 0
	consumed := 0
	newest := ""
	hasNewest := false
	startCursor := checkpoint.startCursor
	ending := ""
	nextCursor := ""
	endpoint := "/data_sources/" + url.PathEscape(checkpoint.dataSourceID) + "/query"
	for attempt := 0; attempt < 5; attempt++ {
		body := notionTriggerQueryBody(checkpoint, config.maxItemsPerPoll-consumed, startCursor)
		response, err := e.request(ctx, req, http.MethodPost, endpoint, body)
		if err != nil {
			return nil, err
		}
		if response.Status == http.StatusBadRequest && startCursor != "" {
			ending = "restarted"
			break
		}
		if err := notionTriggerSuccess(response, "data source query"); err != nil {
			return nil, err
		}
		page, _ := providers.TriggerMap(response.Data)
		if page == nil {
			page = map[string]any{}
		}
		for _, item := range asArray(page["results"]) {
			row, ok := providers.TriggerMap(item)
			if !ok {
				continue
			}
			consumed++
			timestamp, _ := row[checkpoint.cursorField].(string)
			if timestamp != "" {
				newest, hasNewest = notionTriggerLater(newest, hasNewest, timestamp)
			}
			kind := notionTriggerClassify(row, checkpoint)
			if !containsString(config.events, kind) {
				filtered++
			} else {
				events = append(events, notionTriggerEvent(row, kind, config, checkpoint))
			}
		}
		if status, _ := providers.TriggerMap(page["request_status"]); status["type"] == "incomplete" {
			ending = "truncated"
			break
		}
		cursor, _ := page["next_cursor"].(string)
		if page["has_more"] != true || cursor == "" {
			ending = "complete"
			break
		}
		startCursor = cursor
		if consumed >= config.maxItemsPerPoll {
			ending = "next"
			nextCursor = cursor
			break
		}
	}
	if ending == "" {
		ending = "next"
		nextCursor = startCursor
	}
	next := notionTriggerCheckpoint{
		cursorField:  checkpoint.cursorField,
		dataSourceID: checkpoint.dataSourceID,
		target:       checkpoint.target,
	}
	hasMore := ending != "complete"
	if ending == "next" {
		next.since = checkpoint.since
		next.sinceExclusive = checkpoint.sinceExclusive
		next.sinceOnly = checkpoint.sinceOnly
		next.startCursor = nextCursor
	} else {
		advanced := notionTriggerAdvanceCheckpoint(checkpoint, ending, newest, hasNewest, providers.TriggerNow(req))
		next.since = advanced.since
		next.sinceExclusive = advanced.sinceExclusive
		next.sinceOnly = advanced.sinceOnly
	}
	return triggerPollOutputs(notionTriggerCheckpointMap(next), events, filtered, hasMore), nil
}

func (e *NotionTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := notionTriggerResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.seed(ctx, req, config)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	checkpoint, err := notionTriggerReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	if checkpoint.target != notionTriggerTarget(config) {
		seeded, err := e.seed(ctx, req, config)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(seeded, nil, 0, false), nil
	}
	aligned := notionTriggerAlignField(checkpoint, notionTriggerCursorField(config.events))
	return e.drain(ctx, req, config, aligned)
}
