package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const airtableStaleIterator = "LIST_RECORDS_ITERATOR_NOT_AVAILABLE"

// AirtableTriggerExecutor implements airtable.on_record_changed.
type AirtableTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewAirtableTriggerExecutor() *AirtableTriggerExecutor {
	executor := &AirtableTriggerExecutor{client: http.DefaultClient, baseURL: airtableAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "airtable",
		TriggerID: "airtable.on_record_changed",
		Read:      executor.read,
	}
	return executor
}

func (e *AirtableTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type airtableConfig struct {
	baseID            string
	fields            []string
	formula           string
	maxRecordsPerPoll int
	table             string
	triggerField      string
	view              string
}

type airtablePosition struct {
	boundaryIDs     []string
	cursor          string
	cursorExclusive bool
}

type airtableCheckpoint struct {
	airtablePosition
	offset  string
	pending *airtablePosition
}

type airtableRecord struct {
	id         string
	created    string
	fields     map[string]any
	instantStr string
}

type airtableListRun struct {
	offset          string
	offsetWentStale bool
	records         []airtableRecord
}

func airtableResolveConfig(config map[string]any) airtableConfig {
	formula, _ := config["formula"].(string)
	view, _ := config["view"].(string)
	baseID, _ := config["baseId"].(string)
	table, _ := config["tableIdOrName"].(string)
	field, _ := config["triggerField"].(string)
	return airtableConfig{
		baseID:            baseID,
		fields:            triggerPollStringSlice(config["fields"]),
		formula:           strings.TrimSpace(formula),
		maxRecordsPerPoll: triggerPollClampInt(config["maxRecordsPerPoll"], 200, 1, 1000),
		table:             table,
		triggerField:      field,
		view:              strings.TrimSpace(view),
	}
}

func airtableReadPosition(value any) (airtablePosition, bool) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return airtablePosition{}, false
	}
	cursor, ok := triggerPollInstant(object["cursor"])
	if !ok {
		return airtablePosition{}, false
	}
	raw, ok := object["boundaryIds"].([]any)
	if !ok {
		return airtablePosition{}, false
	}
	ids := make([]string, 0, len(raw))
	for _, item := range raw {
		id, ok := item.(string)
		if !ok {
			return airtablePosition{}, false
		}
		ids = append(ids, id)
	}
	exclusive, _ := object["cursorExclusive"].(bool)
	return airtablePosition{boundaryIDs: ids, cursor: cursor, cursorExclusive: exclusive}, true
}

func airtableReadCheckpoint(value any) (airtableCheckpoint, error) {
	position, ok := airtableReadPosition(value)
	if !ok {
		return airtableCheckpoint{}, triggerPollPermanent("Airtable checkpoint is invalid; recreate the Trigger.")
	}
	object, _ := providers.TriggerMap(value)
	offset, _ := object["offset"].(string)
	var pending *airtablePosition
	if object["pending"] != nil {
		resolved, ok := airtableReadPosition(object["pending"])
		if !ok {
			return airtableCheckpoint{}, triggerPollPermanent("Airtable checkpoint is invalid; recreate the Trigger.")
		}
		pending = &resolved
	}
	return airtableCheckpoint{airtablePosition: position, offset: offset, pending: pending}, nil
}

func airtablePositionMap(position airtablePosition) map[string]any {
	ids := make([]any, 0, len(position.boundaryIDs))
	for _, id := range position.boundaryIDs {
		ids = append(ids, id)
	}
	out := map[string]any{"boundaryIds": ids, "cursor": position.cursor}
	if position.cursorExclusive {
		out["cursorExclusive"] = true
	}
	return out
}

func airtableBlank(field string) string {
	return "NOT({" + field + "} = BLANK())"
}

func airtableFormula(conditions []string) string {
	return "AND(" + strings.Join(conditions, ", ") + ")"
}

func airtableSeedBody(config airtableConfig) map[string]any {
	conditions := []string{airtableBlank(config.triggerField)}
	if config.formula != "" {
		conditions = append(conditions, config.formula)
	}
	body := map[string]any{
		"fields":          []any{config.triggerField},
		"filterByFormula": airtableFormula(conditions),
		"pageSize":        100,
		"sort":            []any{map[string]any{"direction": "desc", "field": config.triggerField}},
	}
	if config.view != "" {
		body["view"] = config.view
	}
	return body
}

func airtablePollBody(config airtableConfig, checkpoint airtableCheckpoint) map[string]any {
	parsed := `DATETIME_PARSE("` + checkpoint.cursor + `", "YYYY-MM-DDTHH:mm:ss.SSSZ")`
	cursor := `NOT(IS_BEFORE({` + config.triggerField + `}, ` + parsed + `))`
	if checkpoint.cursorExclusive {
		cursor = `IS_AFTER({` + config.triggerField + `}, ` + parsed + `)`
	}
	conditions := []string{airtableBlank(config.triggerField), cursor}
	if config.formula != "" {
		conditions = append(conditions, config.formula)
	}
	body := map[string]any{
		"filterByFormula": airtableFormula(conditions),
		"pageSize":        min(config.maxRecordsPerPoll, maximumPollEventsPerPage),
		"sort":            []any{map[string]any{"direction": "asc", "field": config.triggerField}},
	}
	if len(config.fields) > 0 {
		fields := append([]string(nil), config.fields...)
		found := false
		for _, field := range fields {
			if field == config.triggerField {
				found = true
				break
			}
		}
		if !found {
			fields = append(fields, config.triggerField)
		}
		items := make([]any, 0, len(fields))
		for _, field := range fields {
			items = append(items, field)
		}
		body["fields"] = items
	}
	if config.view != "" {
		body["view"] = config.view
	}
	if checkpoint.offset != "" {
		body["offset"] = checkpoint.offset
	}
	return body
}

func (e *AirtableTriggerExecutor) list(ctx context.Context, req contract.TriggerExecuteRequest, config airtableConfig, body map[string]any) (triggerPollResponse, error) {
	endpoint := "/v0/" + config.baseID + "/" + url.PathEscape(config.table) + "/listRecords"
	response, err := triggerPollCall(ctx, e.client, e.baseURL, req.Credentials, "Airtable", http.MethodPost, endpoint, nil, body)
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("Airtable proxy request to " + endpoint + " failed.")
	}
	return response, nil
}

func airtableErrorType(data any) string {
	object, ok := providers.TriggerMap(data)
	if !ok {
		return ""
	}
	if text, ok := object["error"].(string); ok {
		return text
	}
	inner, _ := providers.TriggerMap(object["error"])
	text, _ := inner["type"].(string)
	return text
}

func airtableSuccess(response triggerPollResponse, operation string) error {
	if response.Status >= 200 && response.Status < 300 {
		return nil
	}
	if response.Status == http.StatusUnauthorized || response.Status == http.StatusForbidden {
		return triggerPollConnection("Airtable " + operation + " rejected the Connection.")
	}
	if response.Status == http.StatusNotFound {
		return triggerPollPermanent("The Airtable base or table was not found.")
	}
	if response.Status == http.StatusUnprocessableEntity && airtableErrorType(response.Data) != airtableStaleIterator {
		return triggerPollPermanent("Airtable rejected the trigger field, formula, or view.")
	}
	return triggerPollTransient(triggerPollMessage("Airtable "+operation+" failed with status %d.", response.Status))
}

func airtableListPage(data any) ([]airtableRecord, string) {
	object, _ := providers.TriggerMap(data)
	raw, _ := object["records"].([]any)
	records := make([]airtableRecord, 0, len(raw))
	for _, item := range raw {
		record, ok := providers.TriggerMap(item)
		if !ok {
			continue
		}
		id, _ := record["id"].(string)
		created, _ := record["createdTime"].(string)
		fields, _ := providers.TriggerMap(record["fields"])
		records = append(records, airtableRecord{id: id, created: created, fields: fields})
	}
	offset, _ := object["offset"].(string)
	return records, offset
}

func (e *AirtableTriggerExecutor) seed(ctx context.Context, req contract.TriggerExecuteRequest, config airtableConfig, now time.Time) (map[string]any, error) {
	response, err := e.list(ctx, req, config, airtableSeedBody(config))
	if err != nil {
		return nil, err
	}
	if err := airtableSuccess(response, "seed list"); err != nil {
		return nil, err
	}
	records, offset := airtableListPage(response.Data)
	if len(records) == 0 {
		return airtablePositionMap(airtablePosition{cursor: triggerPollISO(now)}), nil
	}
	cursor, ok := triggerPollInstant(records[0].fields[config.triggerField])
	if !ok {
		return nil, triggerPollPermanent("The Airtable trigger field is not a time field.")
	}
	boundary := make([]string, 0, len(records))
	for _, record := range records {
		if value, ok := triggerPollInstant(record.fields[config.triggerField]); ok && value == cursor {
			boundary = append(boundary, record.id)
		}
	}
	// Seed establishes a baseline without emitting existing records. When the
	// whole first page shares the cursor and has a next offset, excluding the
	// cursor avoids emitting the remaining baseline records at that timestamp.
	if len(boundary) == len(records) && offset != "" {
		return airtablePositionMap(airtablePosition{cursor: cursor, cursorExclusive: true}), nil
	}
	return airtablePositionMap(airtablePosition{boundaryIDs: boundary, cursor: cursor}), nil
}

func airtableTick(parsed []airtableRecord) *airtablePosition {
	if len(parsed) == 0 {
		return nil
	}
	cursor := parsed[0].instantStr
	for _, record := range parsed[1:] {
		if record.instantStr > cursor {
			cursor = record.instantStr
		}
	}
	ids := make([]string, 0, len(parsed))
	for _, record := range parsed {
		if record.instantStr == cursor {
			ids = append(ids, record.id)
		}
	}
	position := airtablePosition{cursor: cursor, boundaryIDs: ids}
	if len(ids) > 200 {
		position.boundaryIDs = nil
		position.cursorExclusive = true
	}
	return &position
}

func airtableMergePosition(left, right airtablePosition) airtablePosition {
	if right.cursor > left.cursor {
		return right
	}
	if left.cursor > right.cursor {
		return left
	}
	if left.cursorExclusive || right.cursorExclusive {
		return airtablePosition{cursor: left.cursor, cursorExclusive: true}
	}
	seen := make(map[string]bool, len(left.boundaryIDs)+len(right.boundaryIDs))
	ids := make([]string, 0, len(left.boundaryIDs)+len(right.boundaryIDs))
	for _, id := range append(append([]string(nil), left.boundaryIDs...), right.boundaryIDs...) {
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	position := airtablePosition{cursor: left.cursor, boundaryIDs: ids}
	if len(ids) > 200 {
		position.boundaryIDs = nil
		position.cursorExclusive = true
	}
	return position
}

func airtableMerge(left, right *airtablePosition) *airtablePosition {
	if left == nil {
		return right
	}
	if right == nil {
		return left
	}
	merged := airtableMergePosition(*left, *right)
	return &merged
}

func airtableEvent(config airtableConfig, record airtableRecord, timestamp string) map[string]any {
	fields := record.fields
	if fields == nil {
		fields = map[string]any{}
	}
	return triggerPollEvent(record.id+":"+timestamp, map[string]any{
		"baseId":            config.baseID,
		"createdTime":       record.created,
		"fields":            fields,
		"recordId":          record.id,
		"tableIdOrName":     config.table,
		"triggerField":      config.triggerField,
		"triggerFieldValue": timestamp,
	})
}

func (e *AirtableTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := airtableResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.seed(ctx, req, config, providers.TriggerNow(req))
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	checkpoint, err := airtableReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	response, err := e.list(ctx, req, config, airtablePollBody(config, checkpoint))
	if err != nil {
		return nil, err
	}
	run := airtableListRun{}
	if response.Status == http.StatusUnprocessableEntity && airtableErrorType(response.Data) == airtableStaleIterator {
		run.offsetWentStale = true
	} else {
		if err := airtableSuccess(response, "record list"); err != nil {
			return nil, err
		}
		run.records, run.offset = airtableListPage(response.Data)
	}
	parsed := make([]airtableRecord, 0, len(run.records))
	filtered := 0
	for _, record := range run.records {
		value, ok := triggerPollInstant(record.fields[config.triggerField])
		if !ok {
			filtered++
			continue
		}
		record.instantStr = value
		parsed = append(parsed, record)
	}
	events := make([]map[string]any, 0, len(parsed))
	// Offset pages share the same ascending filter, so the start cursor's
	// boundary records always appear on the first page; pending tracks the
	// reached cursor for the final checkpoint, not the event boundary.
	for _, record := range parsed {
		if record.instantStr == checkpoint.cursor && containsString(checkpoint.boundaryIDs, record.id) {
			continue
		}
		events = append(events, airtableEvent(config, record, record.instantStr))
	}
	next := checkpoint.airtablePosition
	hasMore := false
	if !run.offsetWentStale {
		reached := airtableMerge(checkpoint.pending, airtableTick(parsed))
		if run.offset != "" {
			nextMap := airtablePositionMap(checkpoint.airtablePosition)
			// Airtable returns the next page's offset; persist it so the
			// following read advances rather than repeating this page.
			nextMap["offset"] = run.offset
			if reached != nil {
				nextMap["pending"] = airtablePositionMap(*reached)
			}
			hasMore = true
			return triggerPollOutputs(nextMap, events, filtered, hasMore), nil
		}
		if reached != nil {
			next = airtableMergePosition(checkpoint.airtablePosition, *reached)
		}
	}
	return triggerPollOutputs(airtablePositionMap(next), events, filtered, hasMore), nil
}
