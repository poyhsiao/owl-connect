package comms

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

// SlackTriggerExecutor implements slack.on_message_posted.
type SlackTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewSlackTriggerExecutor() *SlackTriggerExecutor {
	executor := &SlackTriggerExecutor{client: http.DefaultClient, baseURL: slackAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "slack",
		TriggerID: "slack.on_message_posted",
		Read:      executor.read,
	}
	return executor
}

func (e *SlackTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type slackTriggerConfig struct {
	channelID             string
	fromUserIDs           []string
	ignoreUserIDs         []string
	includeBotMessages    bool
	includeSystemMessages bool
	maxMessagesPerPoll    int
	textContains          string
}

type slackTriggerCheckpoint struct {
	drainLatest   string
	hasDrain      bool
	lastTs        string
	pendingHighTs string
}

type slackTimedMessage struct {
	message map[string]any
	ts      string
}

var slackPlainSubtypes = map[string]bool{
	"file_share": true, "thread_broadcast": true, "me_message": true, "bot_message": true,
}

var slackCredentialErrors = map[string]bool{
	"invalid_auth": true, "not_authed": true, "token_revoked": true,
	"token_expired": true, "account_inactive": true, "two_factor_setup_required": true,
}

var slackPermanentErrors = map[string]bool{
	"channel_not_found": true, "not_in_channel": true, "not_allowed_token_type": true,
	"access_denied": true, "channel_is_limited_access": true, "ekm_access_denied": true,
	"enterprise_is_restricted": true, "no_permission": true, "team_access_not_granted": true,
	"invalid_ts_oldest": true, "invalid_ts_latest": true, "method_deprecated": true,
	"deprecated_endpoint": true, "accesslimited": true,
}

func slackResolveConfig(config map[string]any) slackTriggerConfig {
	channelID, _ := config["channelId"].(string)
	textContains, _ := config["textContains"].(string)
	includeBots, _ := config["includeBotMessages"].(bool)
	includeSystem, _ := config["includeSystemMessages"].(bool)
	fromIDs, _ := providers.TriggerStringList(config["fromUserIds"])
	ignoreIDs, _ := providers.TriggerStringList(config["ignoreUserIds"])
	return slackTriggerConfig{
		channelID:             channelID,
		fromUserIDs:           fromIDs,
		ignoreUserIDs:         ignoreIDs,
		includeBotMessages:    includeBots,
		includeSystemMessages: includeSystem,
		maxMessagesPerPoll:    triggerPollClampInt(config["maxMessagesPerPoll"], 15, 1, 100),
		textContains:          textContains,
	}
}

func (e *SlackTriggerExecutor) history(ctx context.Context, req contract.TriggerExecuteRequest, query url.Values) (triggerPollResponse, error) {
	response, err := triggerPollCall(ctx, e.client, e.baseURL, req.Credentials, "Slack", http.MethodGet, "/conversations.history", query, nil, nil)
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("Slack proxy request failed.")
	}
	return response, nil
}

func slackSuccess(response triggerPollResponse, operation string) error {
	object, _ := providers.TriggerMap(response.Data)
	if response.Status >= 200 && response.Status < 300 && object["ok"] == true {
		return nil
	}
	code, _ := object["error"].(string)
	if code == "missing_scope" {
		// The reference surfaces scope_missing as a 403; the shared
		// ErrScopeMissing status (422) is for OAuth flow failures.
		err := contract.Errorf(contract.ErrScopeMissing, "Slack history permission is missing for the selected conversation")
		err.Status = http.StatusForbidden
		return err
	}
	if slackCredentialErrors[code] {
		return triggerPollConnection("Slack " + operation + " rejected with " + code + ".")
	}
	if slackPermanentErrors[code] {
		return triggerPollPermanent("Slack " + operation + " rejected with " + code + ".")
	}
	detail := code
	if detail == "" {
		detail = "status " + strconv.Itoa(response.Status)
	}
	return triggerPollTransient(triggerPollMessage("Slack %s failed with %s.", operation, detail))
}

func slackValidTs(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	if strings.Count(value, ".") > 1 || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") {
		return false
	}
	seconds, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return false
	}
	parsed := time.UnixMilli(int64(math.Round(seconds * 1000))).UTC()
	return parsed.Year() >= 1 && parsed.Year() <= 9999
}

type slackHistoryPage struct {
	hasMore  bool
	messages []slackTimedMessage
	raw      map[string]any
}

func slackHistory(response triggerPollResponse) slackHistoryPage {
	object, _ := providers.TriggerMap(response.Data)
	page := slackHistoryPage{hasMore: object["has_more"] == true, raw: object}
	raw, _ := object["messages"].([]any)
	for _, item := range raw {
		message, ok := providers.TriggerMap(item)
		if !ok {
			continue
		}
		ts, _ := message["ts"].(string)
		if slackValidTs(ts) {
			page.messages = append(page.messages, slackTimedMessage{message: message, ts: ts})
		}
	}
	return page
}

func slackReadCheckpoint(value any) (slackTriggerCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return slackTriggerCheckpoint{}, triggerPollPermanent("Slack checkpoint lastTs is missing.")
	}
	lastTs, _ := object["lastTs"].(string)
	if lastTs == "" {
		return slackTriggerCheckpoint{}, triggerPollPermanent("Slack checkpoint lastTs is missing.")
	}
	drainLatest, hasDrain := object["drainLatest"]
	pendingHighTs, hasPending := object["pendingHighTs"]
	if drainLatest == nil && pendingHighTs == nil {
		return slackTriggerCheckpoint{lastTs: lastTs}, nil
	}
	drainText, drainOK := drainLatest.(string)
	pendingText, pendingOK := pendingHighTs.(string)
	if !hasDrain || !hasPending || !drainOK || !pendingOK || drainText == "" || pendingText == "" {
		return slackTriggerCheckpoint{}, triggerPollPermanent("Slack checkpoint drain fields are incomplete.")
	}
	return slackTriggerCheckpoint{drainLatest: drainText, hasDrain: true, lastTs: lastTs, pendingHighTs: pendingText}, nil
}

func slackCheckpointMap(checkpoint slackTriggerCheckpoint) map[string]any {
	out := map[string]any{"lastTs": checkpoint.lastTs}
	if checkpoint.hasDrain {
		out["drainLatest"] = checkpoint.drainLatest
		out["pendingHighTs"] = checkpoint.pendingHighTs
	}
	return out
}

func slackNextCheckpoint(checkpoint slackTriggerCheckpoint, page slackHistoryPage) (slackTriggerCheckpoint, error) {
	var newestTs, oldestTs string
	if len(page.messages) > 0 {
		newestTs = page.messages[0].ts
		oldestTs = page.messages[len(page.messages)-1].ts
	}
	if page.hasMore {
		if newestTs == "" || oldestTs == "" {
			return slackTriggerCheckpoint{}, triggerPollTransient("Slack history reports has_more without a usable timestamp.")
		}
		pending := checkpoint.pendingHighTs
		if !checkpoint.hasDrain {
			pending = newestTs
		}
		return slackTriggerCheckpoint{drainLatest: oldestTs, hasDrain: true, lastTs: checkpoint.lastTs, pendingHighTs: pending}, nil
	}
	if checkpoint.hasDrain {
		return slackTriggerCheckpoint{lastTs: checkpoint.pendingHighTs}, nil
	}
	if newestTs != "" {
		return slackTriggerCheckpoint{lastTs: newestTs}, nil
	}
	return checkpoint, nil
}

func slackMatches(message map[string]any, config slackTriggerConfig) bool {
	subtype, _ := message["subtype"].(string)
	if !config.includeBotMessages && (message["bot_id"] != nil || subtype == "bot_message") {
		return false
	}
	if !config.includeSystemMessages && message["subtype"] != nil && !slackPlainSubtypes[subtype] {
		return false
	}
	user, _ := message["user"].(string)
	if len(config.fromUserIDs) > 0 && (message["user"] == nil || !providers.TriggerContainsString(config.fromUserIDs, user)) {
		return false
	}
	if message["user"] != nil && providers.TriggerContainsString(config.ignoreUserIDs, user) {
		return false
	}
	if config.textContains == "" {
		return true
	}
	text, _ := message["text"].(string)
	return strings.Contains(strings.ToLower(text), strings.ToLower(config.textContains))
}

func slackMessageEvent(entry slackTimedMessage, config slackTriggerConfig) map[string]any {
	message := entry.message
	files := make([]any, 0)
	if raw, ok := message["files"].([]any); ok {
		for _, item := range raw {
			file, _ := providers.TriggerMap(item)
			files = append(files, map[string]any{
				"id": triggerPollStringValue(file["id"]), "mimetype": triggerPollStringValue(file["mimetype"]), "name": triggerPollStringValue(file["name"]),
			})
		}
	}
	return triggerPollEvent(config.channelID+":"+entry.ts, map[string]any{
		"botId":     slackNullableString(message["bot_id"]),
		"channelId": config.channelID,
		"files":     files,
		"messageTs": entry.ts,
		"subtype":   slackNullableString(message["subtype"]),
		"text":      triggerPollStringValue(message["text"]),
		"threadTs":  slackNullableString(message["thread_ts"]),
		"userId":    slackNullableString(message["user"]),
	})
}

func slackNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}

func (e *SlackTriggerExecutor) seed(ctx context.Context, req contract.TriggerExecuteRequest, config slackTriggerConfig) (map[string]any, error) {
	query := url.Values{"channel": {config.channelID}, "limit": {"1"}}
	response, err := e.history(ctx, req, query)
	if err != nil {
		return nil, err
	}
	if err := slackSuccess(response, "baseline history fetch"); err != nil {
		return nil, err
	}
	// The reference only trusts the first message's ts (limit=1); an
	// unusable ts falls back to the seed backoff below.
	object, _ := providers.TriggerMap(response.Data)
	if raw, ok := object["messages"].([]any); ok && len(raw) > 0 {
		if first, ok := providers.TriggerMap(raw[0]); ok {
			if ts, ok := first["ts"].(string); ok && slackValidTs(ts) {
				return map[string]any{"lastTs": ts}, nil
			}
		}
	}
	// Reference falls back to now minus a 60s seed backoff when the newest
	// message has no valid ts.
	seedSeconds := providers.TriggerNow(req).Add(-60 * time.Second).Unix()
	return map[string]any{"lastTs": strconv.FormatInt(seedSeconds, 10) + ".000000"}, nil
}

func (e *SlackTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := slackResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.seed(ctx, req, config)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	checkpoint, err := slackReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"channel":   {config.channelID},
		"inclusive": {"false"},
		"limit":     {strconv.Itoa(config.maxMessagesPerPoll)},
		"oldest":    {checkpoint.lastTs},
	}
	if checkpoint.hasDrain {
		query.Set("latest", checkpoint.drainLatest)
	}
	response, err := e.history(ctx, req, query)
	if err != nil {
		return nil, err
	}
	if err := slackSuccess(response, "history list"); err != nil {
		return nil, err
	}
	page := slackHistory(response)
	events := make([]map[string]any, 0, len(page.messages))
	filtered := 0
	for i := len(page.messages) - 1; i >= 0; i-- {
		entry := page.messages[i]
		if !slackMatches(entry.message, config) {
			filtered++
			continue
		}
		events = append(events, slackMessageEvent(entry, config))
	}
	next, err := slackNextCheckpoint(checkpoint, page)
	if err != nil {
		return nil, err
	}
	return triggerPollOutputs(slackCheckpointMap(next), events, filtered, false), nil
}
