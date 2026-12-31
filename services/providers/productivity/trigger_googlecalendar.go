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

var googlecalendarQuotaReasons = map[string]bool{
	"rateLimitExceeded":     true,
	"userRateLimitExceeded": true,
	"quotaExceeded":         true,
	"usageLimits":           true,
}

// GooglecalendarTriggerExecutor implements googlecalendar.on_event_changed.
type GooglecalendarTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewGooglecalendarTriggerExecutor() *GooglecalendarTriggerExecutor {
	executor := &GooglecalendarTriggerExecutor{client: http.DefaultClient, baseURL: googlecalendarAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "googlecalendar",
		TriggerID: "googlecalendar.on_event_changed",
		Read:      executor.read,
	}
	return executor
}

func (e *GooglecalendarTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type googlecalendarConfig struct {
	calendarID       string
	changes          map[string]bool
	matchTerm        string
	maxEventsPerPoll int
}

type googlecalendarCheckpoint struct {
	calendarID  string
	pageToken   string
	syncToken   string
	seedTimeMin string
}

func googlecalendarResolveConfig(config map[string]any) googlecalendarConfig {
	term, _ := config["matchTerm"].(string)
	calendarID, _ := config["calendarId"].(string)
	changes := make(map[string]bool)
	for _, change := range triggerPollStringSlice(config["changes"]) {
		changes[change] = true
	}
	return googlecalendarConfig{
		calendarID:       calendarID,
		changes:          changes,
		matchTerm:        strings.TrimSpace(term),
		maxEventsPerPoll: triggerPollClampInt(config["maxEventsPerPoll"], 100, 1, 500),
	}
}

func googlecalendarReadCheckpoint(value any) (googlecalendarCheckpoint, bool) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return googlecalendarCheckpoint{}, false
	}
	calendarID, _ := object["calendarId"].(string)
	pageToken, _ := object["pageToken"].(string)
	if syncToken, _ := object["syncToken"].(string); syncToken != "" {
		return googlecalendarCheckpoint{calendarID: calendarID, pageToken: pageToken, syncToken: syncToken}, true
	}
	if seedTimeMin, _ := object["seedTimeMin"].(string); seedTimeMin != "" {
		return googlecalendarCheckpoint{calendarID: calendarID, pageToken: pageToken, seedTimeMin: seedTimeMin}, true
	}
	return googlecalendarCheckpoint{}, false
}

func googlecalendarCheckpointMap(checkpoint googlecalendarCheckpoint) map[string]any {
	out := map[string]any{}
	if checkpoint.calendarID != "" {
		out["calendarId"] = checkpoint.calendarID
	}
	if checkpoint.pageToken != "" {
		out["pageToken"] = checkpoint.pageToken
	}
	if checkpoint.syncToken != "" {
		out["syncToken"] = checkpoint.syncToken
	}
	if checkpoint.seedTimeMin != "" {
		out["seedTimeMin"] = checkpoint.seedTimeMin
	}
	return out
}

func googlecalendarErrorReasons(data any) []string {
	object, ok := providers.TriggerMap(data)
	if !ok {
		return nil
	}
	errObject, _ := providers.TriggerMap(object["error"])
	errors, _ := errObject["errors"].([]any)
	reasons := make([]string, 0, len(errors))
	for _, item := range errors {
		entry, ok := providers.TriggerMap(item)
		if !ok {
			continue
		}
		if reason, ok := entry["reason"].(string); ok {
			reasons = append(reasons, reason)
		}
	}
	return reasons
}

func googlecalendarFullSyncRequired(data any) bool {
	for _, reason := range googlecalendarErrorReasons(data) {
		if reason == "fullSyncRequired" {
			return true
		}
	}
	object, _ := providers.TriggerMap(data)
	errObject, _ := providers.TriggerMap(object["error"])
	message, _ := errObject["message"].(string)
	return strings.Contains(message, "fullSyncRequired")
}

func googlecalendarStalePage(response triggerPollResponse) bool {
	return response.Status == http.StatusBadRequest && !googlecalendarFullSyncRequired(response.Data)
}

func googlecalendarSuccess(response triggerPollResponse, operation string, seeding bool) error {
	if response.Status >= 200 && response.Status < 300 {
		return nil
	}
	if response.Status == http.StatusGone || (response.Status == http.StatusBadRequest && googlecalendarFullSyncRequired(response.Data)) {
		return triggerPollPermanent("Google Calendar sync token expired; recreate the Trigger.")
	}
	if response.Status == http.StatusBadRequest || (response.Status == http.StatusNotFound && seeding) {
		return triggerPollPermanent("Google Calendar " + operation + " rejected the configuration.")
	}
	if response.Status == http.StatusUnauthorized {
		return triggerPollConnection("Google Calendar " + operation + " rejected the Connection.")
	}
	if response.Status == http.StatusForbidden {
		for _, reason := range googlecalendarErrorReasons(response.Data) {
			if googlecalendarQuotaReasons[reason] {
				return triggerPollTransient("Google Calendar " + operation + " was rate limited.")
			}
		}
		return triggerPollConnection("Google Calendar " + operation + " rejected the Connection.")
	}
	return triggerPollTransient(triggerPollMessage("Google Calendar %s failed with status %d.", operation, response.Status))
}

func (e *GooglecalendarTriggerExecutor) list(ctx context.Context, req contract.TriggerExecuteRequest, calendarID string, query url.Values) (triggerPollResponse, error) {
	endpoint := "/calendars/" + url.PathEscape(calendarID) + "/events"
	response, err := triggerPollCall(ctx, e.client, e.baseURL, req.Credentials, "Google Calendar", http.MethodGet, endpoint, query, nil)
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("Google Calendar proxy request to " + endpoint + " failed.")
	}
	return response, nil
}

func (e *GooglecalendarTriggerExecutor) seed(ctx context.Context, req contract.TriggerExecuteRequest, config googlecalendarConfig, timeMin, startPageToken string) (map[string]any, error) {
	pageToken := startPageToken
	for page := 0; page < 2; page++ {
		query := url.Values{
			"maxResults":   {"2500"},
			"showDeleted":  {"true"},
			"singleEvents": {"false"},
			"timeMin":      {timeMin},
		}
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		response, err := e.list(ctx, req, config.calendarID, query)
		if err != nil {
			return nil, err
		}
		if pageToken != "" && googlecalendarStalePage(response) {
			return googlecalendarCheckpointMap(googlecalendarCheckpoint{calendarID: config.calendarID, seedTimeMin: timeMin}), nil
		}
		if err := googlecalendarSuccess(response, "seed full sync", true); err != nil {
			return nil, err
		}
		object, _ := providers.TriggerMap(response.Data)
		if nextSyncToken, _ := object["nextSyncToken"].(string); nextSyncToken != "" {
			return googlecalendarCheckpointMap(googlecalendarCheckpoint{calendarID: config.calendarID, syncToken: nextSyncToken}), nil
		}
		nextPageToken, _ := object["nextPageToken"].(string)
		if nextPageToken == "" {
			return nil, triggerPollTransient("Google Calendar seed response has no continuation token.")
		}
		pageToken = nextPageToken
	}
	return googlecalendarCheckpointMap(googlecalendarCheckpoint{
		calendarID:  config.calendarID,
		pageToken:   pageToken,
		seedTimeMin: timeMin,
	}), nil
}

func googlecalendarEpochSecond(value string) (int64, bool) {
	parsed, ok := triggerPollTime(value)
	if !ok {
		return 0, false
	}
	return parsed.Unix(), true
}

func googlecalendarISO(value string) any {
	parsed, ok := triggerPollTime(value)
	if !ok {
		return nil
	}
	return triggerPollISO(parsed)
}

func googlecalendarClassify(item map[string]any) string {
	if stringValue(item["status"]) == "cancelled" {
		return "cancelled"
	}
	created, createdOK := googlecalendarEpochSecond(stringValue(item["created"]))
	updated, updatedOK := googlecalendarEpochSecond(stringValue(item["updated"]))
	if createdOK && updatedOK && created == updated {
		return "created"
	}
	return "updated"
}

func googlecalendarMatches(item map[string]any, term string) bool {
	if term == "" {
		return true
	}
	needle := strings.ToLower(term)
	candidates := []string{stringValue(item["summary"]), stringValue(item["description"]), stringValue(item["location"])}
	for _, attendee := range asArray(item["attendees"]) {
		object, ok := providers.TriggerMap(attendee)
		if ok {
			candidates = append(candidates, stringValue(object["email"]))
		}
	}
	for _, candidate := range candidates {
		if strings.Contains(strings.ToLower(candidate), needle) {
			return true
		}
	}
	return false
}

func googlecalendarAttendeeEmails(item map[string]any) []any {
	emails := make([]any, 0)
	for _, attendee := range asArray(item["attendees"]) {
		object, ok := providers.TriggerMap(attendee)
		if !ok {
			continue
		}
		if email, _ := object["email"].(string); email != "" {
			emails = append(emails, email)
		}
	}
	return emails
}

func googlecalendarOptionalString(item map[string]any, key string) any {
	value, ok := item[key]
	if !ok || value == nil {
		return nil
	}
	return value
}

func googlecalendarEvent(item map[string]any, eventID, change, calendarID string) map[string]any {
	updated := stringValue(item["updated"])
	etag := stringValue(item["etag"])
	start, _ := providers.TriggerMap(item["start"])
	creator, _ := providers.TriggerMap(item["creator"])
	organizer, _ := providers.TriggerMap(item["organizer"])
	dedupe := eventID + ":" + updated
	if updated == "" {
		dedupe = eventID + ":" + etag
	}
	return triggerPollEvent(dedupe, map[string]any{
		"attendeeEmails":   googlecalendarAttendeeEmails(item),
		"calendarId":       calendarID,
		"changeType":       change,
		"created":          googlecalendarISO(stringValue(item["created"])),
		"creatorEmail":     googlecalendarOptionalString(creator, "email"),
		"description":      googlecalendarOptionalString(item, "description"),
		"end":              googlecalendarOptionalString(item, "end"),
		"eventId":          eventID,
		"eventType":        googlecalendarOptionalString(item, "eventType"),
		"htmlLink":         googlecalendarOptionalString(item, "htmlLink"),
		"isAllDay":         start["date"] != nil,
		"location":         googlecalendarOptionalString(item, "location"),
		"organizerEmail":   googlecalendarOptionalString(organizer, "email"),
		"recurringEventId": googlecalendarOptionalString(item, "recurringEventId"),
		"start":            googlecalendarOptionalString(item, "start"),
		"status":           stringValue(item["status"]),
		"summary":          googlecalendarOptionalString(item, "summary"),
		"updated":          googlecalendarISO(updated),
	})
}

func (e *GooglecalendarTriggerExecutor) incremental(ctx context.Context, req contract.TriggerExecuteRequest, config googlecalendarConfig, checkpoint googlecalendarCheckpoint) (map[string]any, error) {
	query := url.Values{
		"maxResults":   {strconv.Itoa(min(config.maxEventsPerPoll, maximumPollEventsPerPage))},
		"showDeleted":  {"true"},
		"singleEvents": {"false"},
		"syncToken":    {checkpoint.syncToken},
	}
	if checkpoint.pageToken != "" {
		query.Set("pageToken", checkpoint.pageToken)
	}
	response, err := e.list(ctx, req, config.calendarID, query)
	if err != nil {
		return nil, err
	}
	if checkpoint.pageToken != "" && googlecalendarStalePage(response) {
		return triggerPollOutputs(googlecalendarCheckpointMap(googlecalendarCheckpoint{
			calendarID: config.calendarID,
			syncToken:  checkpoint.syncToken,
		}), nil, 0, false), nil
	}
	if err := googlecalendarSuccess(response, "incremental sync", false); err != nil {
		return nil, err
	}
	object, _ := providers.TriggerMap(response.Data)
	events := make([]map[string]any, 0)
	filtered := 0
	for _, raw := range asArray(object["items"]) {
		item, ok := providers.TriggerMap(raw)
		if !ok {
			continue
		}
		eventID := stringValue(item["id"])
		if eventID == "" {
			continue
		}
		change := googlecalendarClassify(item)
		if !config.changes[change] || !googlecalendarMatches(item, config.matchTerm) {
			filtered++
			continue
		}
		events = append(events, googlecalendarEvent(item, eventID, change, config.calendarID))
	}
	if nextSyncToken, _ := object["nextSyncToken"].(string); nextSyncToken != "" {
		return triggerPollOutputs(googlecalendarCheckpointMap(googlecalendarCheckpoint{
			calendarID: config.calendarID,
			syncToken:  nextSyncToken,
		}), events, filtered, false), nil
	}
	nextPageToken, _ := object["nextPageToken"].(string)
	if nextPageToken == "" {
		return nil, triggerPollTransient("Google Calendar sync response has no continuation token.")
	}
	return triggerPollOutputs(googlecalendarCheckpointMap(googlecalendarCheckpoint{
		calendarID: config.calendarID,
		pageToken:  nextPageToken,
		syncToken:  checkpoint.syncToken,
	}), events, filtered, true), nil
}

func (e *GooglecalendarTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := googlecalendarResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.seed(ctx, req, config, triggerPollISO(providers.TriggerNow(req)), "")
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	checkpoint, ok := googlecalendarReadCheckpoint(checkpointValue)
	if !ok {
		return nil, triggerPollPermanent("Google Calendar checkpoint is invalid; recreate the Trigger.")
	}
	if checkpoint.calendarID != config.calendarID {
		checkpoint, err := e.seed(ctx, req, config, triggerPollISO(providers.TriggerNow(req)), "")
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	if checkpoint.seedTimeMin != "" {
		checkpoint, err := e.seed(ctx, req, config, checkpoint.seedTimeMin, checkpoint.pageToken)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	return e.incremental(ctx, req, config, checkpoint)
}
