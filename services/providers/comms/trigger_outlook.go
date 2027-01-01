package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

// OutlookTriggerExecutor implements outlook.on_message_received.
type OutlookTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewOutlookTriggerExecutor() *OutlookTriggerExecutor {
	executor := &OutlookTriggerExecutor{client: http.DefaultClient, baseURL: outlookAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "outlook",
		TriggerID: "outlook.on_message_received",
		Read:      executor.read,
	}
	return executor
}

func (e *OutlookTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

const outlookMessageSelect = "id,internetMessageId,conversationId,subject,bodyPreview,from,toRecipients,receivedDateTime,hasAttachments,isRead,isDraft,importance,categories,parentFolderId,webLink"
const outlookSeedAnchor = "1970-01-01T00:00:00Z"

type outlookTriggerConfig struct {
	folder              string
	includeDrafts       bool
	maxMessagesPerPoll  int
	readStatus          string
	senderAddress       string
	subjectContains     string
	withAttachmentsOnly bool
}

type outlookTriggerCheckpoint struct {
	boundaryMessageIDs   []string
	lastReceivedDateTime string
}

func outlookResolveConfig(config map[string]any) outlookTriggerConfig {
	folder, _ := config["folder"].(string)
	readStatus, _ := config["readStatus"].(string)
	sender, _ := config["senderAddress"].(string)
	subject, _ := config["subjectContains"].(string)
	includeDrafts, _ := config["includeDrafts"].(bool)
	withAttachments, _ := config["withAttachmentsOnly"].(bool)
	return outlookTriggerConfig{
		folder:              folder,
		includeDrafts:       includeDrafts,
		maxMessagesPerPoll:  triggerPollClampInt(config["maxMessagesPerPoll"], 25, 1, 100),
		readStatus:          readStatus,
		senderAddress:       strings.TrimSpace(sender),
		subjectContains:     strings.TrimSpace(subject),
		withAttachmentsOnly: withAttachments,
	}
}

func outlookEndpoint(folder string) string {
	if folder == "" {
		return "/me/messages"
	}
	return "/me/mailFolders/" + url.PathEscape(folder) + "/messages"
}

func outlookFilter(config outlookTriggerConfig, watermark string) string {
	clauses := []string{"receivedDateTime ge " + watermark}
	if config.readStatus == "Unread" {
		clauses = append(clauses, "isRead eq false")
	}
	if config.readStatus == "Read" {
		clauses = append(clauses, "isRead eq true")
	}
	if config.withAttachmentsOnly {
		clauses = append(clauses, "hasAttachments eq true")
	}
	if config.senderAddress != "" {
		clauses = append(clauses, "from/emailAddress/address eq '"+strings.ReplaceAll(config.senderAddress, "'", "''")+"'")
	}
	return strings.Join(clauses, " and ")
}

func (e *OutlookTriggerExecutor) get(ctx context.Context, req contract.TriggerExecuteRequest, path string, query url.Values) (triggerPollResponse, error) {
	response, err := triggerPollCall(ctx, e.client, e.baseURL, req.Credentials, "Outlook", http.MethodGet, path, query, nil, map[string]string{"prefer": `IdType="ImmutableId"`})
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("Outlook proxy request to " + path + " failed.")
	}
	return response, nil
}

func outlookErrorCodes(data any) map[string]bool {
	codes := make(map[string]bool)
	value, _ := providers.TriggerMap(data)
	current := value["error"]
	for depth := 0; depth < 4; depth++ {
		errorObject, ok := providers.TriggerMap(current)
		if !ok {
			break
		}
		if code, ok := errorObject["code"].(string); ok && code != "" {
			codes[strings.ToLower(code)] = true
		}
		if inner, ok := errorObject["innerError"]; ok && inner != nil {
			current = inner
		} else {
			current = errorObject["innererror"]
		}
	}
	return codes
}

func outlookSuccess(response triggerPollResponse, operation string) error {
	if response.Status >= 200 && response.Status < 300 {
		return nil
	}
	codes := outlookErrorCodes(response.Data)
	switch {
	case response.Status == http.StatusUnauthorized:
		return triggerPollConnection("Outlook " + operation + " rejected the Connection.")
	case response.Status == http.StatusForbidden && codes["mailboxnotenabledforrestapi"]:
		return triggerPollPermanent("The Outlook mailbox is not reachable through the Graph mail APIs.")
	case response.Status == http.StatusForbidden && (codes["accessdenied"] || codes["erroraccessdenied"]):
		return triggerPollConnection("Outlook " + operation + " rejected the Connection.")
	case response.Status == http.StatusNotFound && (codes["erroritemnotfound"] || codes["itemnotfound"]):
		return triggerPollPermanent("The configured Outlook folder does not exist.")
	case response.Status == http.StatusBadRequest && (codes["errorinvalididmalformed"] || codes["inefficientfilter"]):
		return triggerPollPermanent("Outlook rejected the configured folder or filters.")
	}
	return triggerPollTransient(triggerPollMessage("Outlook %s failed with status %d.", operation, response.Status))
}

// outlookNextLinkQuery preserves Graph's continuation query. Graph messages
// paging may use $skip or $skiptoken depending on the endpoint, so replaying
// only $skiptoken can strand later pages; the host is ignored and the
// configured endpoint path is always reused.
func outlookNextLinkQuery(data any) (url.Values, bool, error) {
	object, _ := providers.TriggerMap(data)
	link, _ := object["@odata.nextLink"].(string)
	if link == "" {
		return nil, false, nil
	}
	parsed, err := url.Parse(link)
	if err != nil {
		return nil, true, triggerPollTransient("Outlook nextLink could not be parsed.")
	}
	query := parsed.Query()
	if len(query) == 0 {
		return nil, false, nil
	}
	return query, true, nil
}

func outlookAllProcessed(rows []map[string]any, processed map[string]bool) bool {
	for _, row := range rows {
		id, ok := row["id"].(string)
		if !ok || !processed[id] {
			return false
		}
	}
	return true
}

func outlookMessages(data any) []map[string]any {
	object, _ := providers.TriggerMap(data)
	raw, _ := object["value"].([]any)
	rows := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if row, ok := providers.TriggerMap(item); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

func outlookTimeMillis(value any) (int64, bool) {
	text, ok := value.(string)
	if !ok || text == "" {
		return 0, false
	}
	parsed, ok := triggerPollTime(text)
	if !ok {
		return 0, false
	}
	return parsed.UnixMilli(), true
}

func outlookReadCheckpoint(value any) (outlookTriggerCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return outlookTriggerCheckpoint{}, triggerPollPermanent("Outlook checkpoint is invalid; recreate the Trigger.")
	}
	watermark, _ := object["lastReceivedDateTime"].(string)
	if _, valid := outlookTimeMillis(watermark); !valid {
		return outlookTriggerCheckpoint{}, triggerPollPermanent("Outlook checkpoint is invalid; recreate the Trigger.")
	}
	boundary := []string{}
	if raw, ok := object["boundaryMessageIds"].([]any); ok {
		for _, item := range raw {
			if id, ok := item.(string); ok && id != "" {
				boundary = append(boundary, id)
			}
		}
	}
	return outlookTriggerCheckpoint{boundaryMessageIDs: boundary, lastReceivedDateTime: watermark}, nil
}

func outlookCheckpointMap(checkpoint outlookTriggerCheckpoint) map[string]any {
	ids := make([]any, 0, len(checkpoint.boundaryMessageIDs))
	for _, id := range checkpoint.boundaryMessageIDs {
		ids = append(ids, id)
	}
	return map[string]any{"boundaryMessageIds": ids, "lastReceivedDateTime": checkpoint.lastReceivedDateTime}
}

func (e *OutlookTriggerExecutor) seed(ctx context.Context, req contract.TriggerExecuteRequest, config outlookTriggerConfig) (outlookTriggerCheckpoint, error) {
	endpoint := outlookEndpoint(config.folder)
	marker, err := e.get(ctx, req, endpoint, url.Values{
		"$orderby": {"receivedDateTime desc"},
		"$select":  {"id,receivedDateTime"},
		"$top":     {"100"},
	})
	if err != nil {
		return outlookTriggerCheckpoint{}, err
	}
	if err := outlookSuccess(marker, "seed marker fetch"); err != nil {
		return outlookTriggerCheckpoint{}, err
	}
	shape, err := e.get(ctx, req, endpoint, url.Values{
		"$filter":  {outlookFilter(config, outlookSeedAnchor)},
		"$orderby": {"receivedDateTime desc"},
		"$top":     {"1"},
	})
	if err != nil {
		return outlookTriggerCheckpoint{}, err
	}
	if err := outlookSuccess(shape, "seed filter shape check"); err != nil {
		return outlookTriggerCheckpoint{}, err
	}
	rows := outlookMessages(marker.Data)
	var newestMs int64
	var newestISO string
	found := false
	for _, row := range rows {
		if ms, ok := outlookTimeMillis(row["receivedDateTime"]); ok {
			if text, _ := row["receivedDateTime"].(string); text != "" && (!found || ms > newestMs) {
				newestMs, newestISO, found = ms, text, true
			}
		}
	}
	if !found {
		return outlookTriggerCheckpoint{boundaryMessageIDs: []string{}, lastReceivedDateTime: triggerPollISO(providers.TriggerNow(req))}, nil
	}
	boundaryRows := make([]map[string]any, 0)
	for _, row := range rows {
		if ms, ok := outlookTimeMillis(row["receivedDateTime"]); ok && ms == newestMs {
			boundaryRows = append(boundaryRows, row)
		}
	}
	if len(boundaryRows) >= config.maxMessagesPerPoll {
		next := time.UnixMilli(newestMs + 1000).UTC()
		return outlookTriggerCheckpoint{boundaryMessageIDs: []string{}, lastReceivedDateTime: triggerPollISO(next)}, nil
	}
	ids := make([]string, 0, len(boundaryRows))
	for _, row := range boundaryRows {
		if id, ok := row["id"].(string); ok && id != "" {
			ids = append(ids, id)
		}
	}
	return outlookTriggerCheckpoint{boundaryMessageIDs: ids, lastReceivedDateTime: newestISO}, nil
}

func outlookMatches(message map[string]any, config outlookTriggerConfig) bool {
	if message["isDraft"] == true && !config.includeDrafts {
		return false
	}
	if config.subjectContains == "" {
		return true
	}
	subject, _ := message["subject"].(string)
	return strings.Contains(strings.ToLower(subject), strings.ToLower(config.subjectContains))
}

func outlookRecipientAddress(recipient map[string]any) (string, bool) {
	address, _ := providers.TriggerMap(recipient["emailAddress"])
	text, ok := address["address"].(string)
	return text, ok
}

func outlookEvent(message map[string]any, id string) map[string]any {
	from, _ := providers.TriggerMap(message["from"])
	fromAddress, _ := providers.TriggerMap(from["emailAddress"])
	categories := make([]any, 0)
	if raw, ok := message["categories"].([]any); ok {
		for _, item := range raw {
			if text, ok := item.(string); ok {
				categories = append(categories, text)
			}
		}
	}
	to := make([]any, 0)
	if raw, ok := message["toRecipients"].([]any); ok {
		for _, item := range raw {
			recipient, _ := providers.TriggerMap(item)
			if address, ok := outlookRecipientAddress(recipient); ok {
				to = append(to, address)
			}
		}
	}
	boolValue := func(key string) bool { value, _ := message[key].(bool); return value }
	return triggerPollEvent(id, map[string]any{
		"bodyPreview":       triggerPollStringValue(message["bodyPreview"]),
		"categories":        categories,
		"conversationId":    triggerPollStringValue(message["conversationId"]),
		"from":              triggerPollStringValue(fromAddress["address"]),
		"fromName":          triggerPollStringValue(fromAddress["name"]),
		"hasAttachments":    boolValue("hasAttachments"),
		"importance":        triggerPollStringValue(message["importance"]),
		"internetMessageId": triggerPollStringValue(message["internetMessageId"]),
		"isDraft":           boolValue("isDraft"),
		"isRead":            boolValue("isRead"),
		"messageId":         id,
		"parentFolderId":    triggerPollStringValue(message["parentFolderId"]),
		"receivedDateTime":  triggerPollStringValue(message["receivedDateTime"]),
		"subject":           triggerPollStringValue(message["subject"]),
		"to":                to,
		"webLink":           triggerPollStringValue(message["webLink"]),
	})
}

func (e *OutlookTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := outlookResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.seed(ctx, req, config)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(outlookCheckpointMap(checkpoint), nil, 0, false), nil
	}
	checkpoint, err := outlookReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	processed := make(map[string]bool, len(checkpoint.boundaryMessageIDs))
	for _, id := range checkpoint.boundaryMessageIDs {
		processed[id] = true
	}
	// A full page of only already-processed boundary messages does not mean
	// the cursor is stuck: the page may simply be exhausted, or unread
	// messages may follow it via @odata.nextLink. Follow the continuation
	// only while every row seen so far is already processed, so unread
	// messages after a full boundary page stay reachable; an exhausted
	// processed page then falls through to an empty successful poll.
	rows := make([]map[string]any, 0)
	var lastPage []map[string]any
	var nextQuery url.Values
	hasMorePages := false
	seenContinuations := make(map[string]bool)
	for {
		query := url.Values{
			"$filter":  {outlookFilter(config, checkpoint.lastReceivedDateTime)},
			"$orderby": {"receivedDateTime asc"},
			"$select":  {outlookMessageSelect},
			"$top":     {strconv.Itoa(config.maxMessagesPerPoll)},
		}
		if nextQuery != nil {
			query = nextQuery
		}
		response, err := e.get(ctx, req, outlookEndpoint(config.folder), query)
		if err != nil {
			return nil, err
		}
		if err := outlookSuccess(response, "message list"); err != nil {
			return nil, err
		}
		lastPage = outlookMessages(response.Data)
		rows = append(rows, lastPage...)
		next, hasNext, err := outlookNextLinkQuery(response.Data)
		if err != nil {
			return nil, err
		}
		if !hasNext {
			break
		}
		key := next.Encode()
		if seenContinuations[key] {
			break
		}
		if !outlookAllProcessed(rows, processed) {
			hasMorePages = true
			break
		}
		seenContinuations[key] = true
		nextQuery = next
	}
	if len(rows) == 0 {
		return triggerPollOutputs(outlookCheckpointMap(checkpoint), nil, 0, hasMorePages), nil
	}
	previousMs, _ := outlookTimeMillis(checkpoint.lastReceivedDateTime)
	watermarkMs := previousMs
	watermark := checkpoint.lastReceivedDateTime
	for _, row := range rows {
		ms, ok := outlookTimeMillis(row["receivedDateTime"])
		if _, hasText := row["receivedDateTime"].(string); hasText && ok && ms > watermarkMs {
			watermarkMs = ms
			watermark = row["receivedDateTime"].(string)
		}
	}
	moved := watermarkMs > previousMs
	full := len(lastPage) >= config.maxMessagesPerPoll
	boundarySet := make(map[string]bool)
	boundaryOrder := []string{}
	addBoundary := func(id string) {
		if !boundarySet[id] {
			boundarySet[id] = true
			boundaryOrder = append(boundaryOrder, id)
		}
	}
	if !moved {
		for _, id := range checkpoint.boundaryMessageIDs {
			addBoundary(id)
		}
	}
	events := make([]map[string]any, 0, len(rows))
	filtered := 0
	for _, row := range rows {
		id, _ := row["id"].(string)
		if id == "" {
			continue
		}
		if ms, ok := outlookTimeMillis(row["receivedDateTime"]); ok && ms == watermarkMs {
			addBoundary(id)
		}
		if processed[id] {
			continue
		}
		if !outlookMatches(row, config) {
			filtered++
			continue
		}
		events = append(events, outlookEvent(row, id))
	}
	hasMore := hasMorePages || (full && (moved || len(events) > 0))
	next := outlookTriggerCheckpoint{boundaryMessageIDs: boundaryOrder, lastReceivedDateTime: watermark}
	return triggerPollOutputs(outlookCheckpointMap(next), events, filtered, hasMore), nil
}
