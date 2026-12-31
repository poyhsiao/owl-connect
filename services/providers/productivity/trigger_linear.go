package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const (
	linearOverlapMs = 60_000
	linearPageSize  = 50
)

var linearUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var linearColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
var linearTimestampPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)

// LinearTriggerExecutor implements linear.on_issue_changed.
type LinearTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewLinearTriggerExecutor() *LinearTriggerExecutor {
	executor := &LinearTriggerExecutor{client: http.DefaultClient, baseURL: linearAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "linear",
		TriggerID: "linear.on_issue_changed",
		Options:   executor.options,
		Read:      executor.read,
	}
	return executor
}

func (e *LinearTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type linearCheckpoint struct {
	startedAt string
	since     string
	until     string
	after     string
}

type linearConfig struct {
	teamID   string
	stateIDs []string
}

type linearGraphQLResult struct {
	Data   map[string]any
	Errors []any
}

func linearConfigFrom(req contract.TriggerExecuteRequest) (linearConfig, error) {
	config := providers.TriggerInputConfig(req)
	teamID, _ := config["teamId"].(string)
	teamID = strings.ToLower(teamID)
	stateIDs := triggerPollStringSlice(config["stateIds"])
	if !linearUUIDPattern.MatchString(teamID) || len(stateIDs) > 50 {
		return linearConfig{}, triggerPollPermanent("Linear Issue configuration is invalid.")
	}
	for _, id := range stateIDs {
		if !linearUUIDPattern.MatchString(id) {
			return linearConfig{}, triggerPollPermanent("Linear Issue configuration is invalid.")
		}
	}
	return linearConfig{teamID: teamID, stateIDs: stateIDs}, nil
}

func linearTimestamp(value any) (time.Time, bool) {
	text, ok := value.(string)
	if !ok || len(text) > 40 || !linearTimestampPattern.MatchString(text) {
		return time.Time{}, false
	}
	parsed, ok := triggerPollTime(text)
	return parsed.Truncate(time.Millisecond), ok
}

func linearReadCheckpoint(value any) (linearCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return linearCheckpoint{}, triggerPollPermanent("Linear Issue checkpoint is invalid.")
	}
	startedAt, startedOK := linearTimestamp(object["startedAt"])
	since, sinceOK := linearTimestamp(object["since"])
	if !startedOK || !sinceOK || since.Before(startedAt) {
		return linearCheckpoint{}, triggerPollPermanent("Linear Issue checkpoint is invalid.")
	}
	checkpoint := linearCheckpoint{
		startedAt: object["startedAt"].(string),
		since:     object["since"].(string),
	}
	if object["until"] != nil {
		until, untilOK := linearTimestamp(object["until"])
		if !untilOK || until.Before(since) {
			return linearCheckpoint{}, triggerPollPermanent("Linear Issue checkpoint is invalid.")
		}
		checkpoint.until = object["until"].(string)
	}
	if object["after"] != nil {
		after, ok := object["after"].(string)
		if !ok || after == "" || len(after) > 4096 || checkpoint.until == "" {
			return linearCheckpoint{}, triggerPollPermanent("Linear Issue checkpoint is invalid.")
		}
		checkpoint.after = after
	}
	return checkpoint, nil
}

func linearCheckpointMap(checkpoint linearCheckpoint) map[string]any {
	out := map[string]any{"startedAt": checkpoint.startedAt, "since": checkpoint.since}
	if checkpoint.until != "" {
		out["until"] = checkpoint.until
	}
	if checkpoint.after != "" {
		out["after"] = checkpoint.after
	}
	return out
}

func (e *LinearTriggerExecutor) query(ctx context.Context, req contract.TriggerExecuteRequest, document string, variables map[string]any) (map[string]any, error) {
	result, err := triggerPollCallAuth(ctx, e.client, e.baseURL, req.Credentials, "Linear", linearRawAPIKey(req), http.MethodPost, "/graphql", nil, map[string]any{
		"query":     document,
		"variables": variables,
	})
	if err != nil {
		return nil, triggerPollTransient("Linear proxy request to /graphql failed.")
	}
	if result.Status == http.StatusUnauthorized || result.Status == http.StatusForbidden {
		return nil, triggerPollConnection("Linear Issue access requires authorization.")
	}
	if result.Status == http.StatusTooManyRequests {
		return nil, triggerPollTransient("Linear Issue checks were rate limited.")
	}
	body, _ := providers.TriggerMap(result.Data)
	if body != nil && len(asArray(body["errors"])) > 0 {
		codes := make(map[string]bool)
		for _, item := range asArray(body["errors"]) {
			entry, ok := providers.TriggerMap(item)
			if !ok {
				continue
			}
			extensions, _ := providers.TriggerMap(entry["extensions"])
			if code, ok := extensions["code"].(string); ok {
				codes[code] = true
			}
		}
		if codes["UNAUTHENTICATED"] || codes["FORBIDDEN"] || codes["AUTHENTICATION_ERROR"] {
			return nil, triggerPollConnection("Linear Issue access requires authorization.")
		}
		if codes["RATELIMITED"] {
			return nil, triggerPollTransient("Linear Issue checks were rate limited.")
		}
		if codes["GRAPHQL_VALIDATION_FAILED"] || codes["BAD_USER_INPUT"] {
			return nil, triggerPollPermanent("Linear rejected the Issue query configuration.")
		}
		return nil, triggerPollTransient("Linear Issue query failed; progress was retained.")
	}
	if result.Status != http.StatusOK || body == nil {
		return nil, triggerPollTransient(triggerPollMessage("Linear returned an invalid query response (HTTP %d).", result.Status))
	}
	data, ok := providers.TriggerMap(body["data"])
	if !ok {
		return nil, triggerPollTransient(triggerPollMessage("Linear returned an invalid query response (HTTP %d).", result.Status))
	}
	if body["errors"] != nil {
		if _, ok := body["errors"].([]any); !ok {
			return nil, triggerPollTransient(triggerPollMessage("Linear returned an invalid query response (HTTP %d).", result.Status))
		}
	}
	return data, nil
}

func linearRawAPIKey(req contract.TriggerExecuteRequest) bool {
	if req.AuthType == models.AuthAPIKey {
		return true
	}
	if req.AuthType != "" {
		return false
	}
	var payload map[string]any
	if json.Unmarshal([]byte(req.Credentials), &payload) == nil {
		key, _ := payload["apiKey"].(string)
		return strings.TrimSpace(key) != ""
	}
	return false
}

func linearRequireTeam(value any, teamID string) (map[string]any, error) {
	if value == nil {
		return nil, triggerPollPermanent("The Linear team is unavailable or not accessible to this Connection.")
	}
	team, ok := providers.TriggerMap(value)
	if !ok || stringValue(team["id"]) != teamID {
		return nil, triggerPollTransient("Linear returned an invalid Team.")
	}
	return team, nil
}

func linearPage(value any, maxItems int) ([]any, bool, string, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return nil, false, "", triggerPollTransient("Linear returned an invalid configuration options.")
	}
	nodes := asArray(object["nodes"])
	pageInfo, ok := providers.TriggerMap(object["pageInfo"])
	hasNextPage, hasFlag := pageInfo["hasNextPage"].(bool)
	if len(nodes) > maxItems || !ok || !hasFlag {
		return nil, false, "", triggerPollTransient("Linear returned an invalid configuration options.")
	}
	return nodes, hasNextPage, stringValue(pageInfo["endCursor"]), nil
}

func (e *LinearTriggerExecutor) options(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	field := stringValue(req.Input["field"])
	if field != "teamId" && field != "stateIds" {
		return nil, triggerPollPermanent("Unknown Linear configuration field.")
	}
	config := providers.TriggerInputConfig(req)
	teamID, _ := config["teamId"].(string)
	teamID = strings.ToLower(teamID)
	if field == "stateIds" && !linearUUIDPattern.MatchString(teamID) {
		return nil, triggerPollPermanent("Select a Linear Team first.")
	}
	choices := make([]map[string]any, 0)
	seenCursors := make(map[string]bool)
	after := ""
	for range 10 {
		variables := map[string]any{"after": after}
		document := "query LinearTeams($after: String) { teams(first: 100, after: $after) { nodes { id name key } pageInfo { hasNextPage endCursor } } }"
		if field == "stateIds" {
			document = "query LinearStates($teamId: String!, $after: String) { team(id: $teamId) { id states(first: 100, after: $after) { nodes { id name color position } pageInfo { hasNextPage endCursor } } } }"
			variables["teamId"] = teamID
		}
		data, err := e.query(ctx, req, document, variables)
		if err != nil {
			return nil, err
		}
		var values any
		if field == "teamId" {
			values = data["teams"]
		} else {
			team, err := linearRequireTeam(data["team"], teamID)
			if err != nil {
				return nil, err
			}
			values = team["states"]
		}
		nodes, hasNextPage, cursor, err := linearPage(values, 100)
		if err != nil {
			return nil, err
		}
		for _, raw := range nodes {
			item, ok := providers.TriggerMap(raw)
			if !ok {
				return nil, triggerPollTransient("Linear returned an invalid configuration option.")
			}
			id, _ := item["id"].(string)
			name, _ := item["name"].(string)
			if !linearUUIDPattern.MatchString(id) || name == "" {
				return nil, triggerPollTransient("Linear returned an invalid configuration option.")
			}
			choice := map[string]any{"value": id}
			if field == "teamId" {
				key, ok := item["key"].(string)
				if !ok {
					return nil, triggerPollTransient("Linear returned an invalid configuration option.")
				}
				choice["label"] = name + " (" + key + ")"
			} else {
				color, _ := item["color"].(string)
				if !linearColorPattern.MatchString(color) {
					return nil, triggerPollTransient("Linear returned an invalid configuration option.")
				}
				choice["label"] = name
				choice["color"] = color
			}
			choices = append(choices, choice)
		}
		if !hasNextPage {
			return choices, nil
		}
		if cursor == "" || len(cursor) > 4096 || seenCursors[cursor] || len(nodes) == 0 {
			return nil, triggerPollTransient("Linear returned an invalid options cursor.")
		}
		seenCursors[cursor] = true
		after = cursor
	}
	return nil, triggerPollPermanent("The Linear options list exceeds the supported limit of 1000 entries.")
}

func (e *LinearTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config, err := linearConfigFrom(req)
	if err != nil {
		return nil, err
	}
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		data, err := e.query(ctx, req, "query LinearTeam($teamId: String!) { team(id: $teamId) { id } }", map[string]any{"teamId": config.teamID})
		if err != nil {
			return nil, err
		}
		if _, err := linearRequireTeam(data["team"], config.teamID); err != nil {
			return nil, err
		}
		startedAt := triggerPollISO(providers.TriggerNow(req))
		return triggerPollOutputs(linearCheckpointMap(linearCheckpoint{startedAt: startedAt, since: startedAt}), nil, 0, false), nil
	}
	checkpoint, err := linearReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	sinceTime, _ := linearTimestamp(checkpoint.since)
	startedTime, _ := linearTimestamp(checkpoint.startedAt)
	now := providers.TriggerNow(req)
	until := checkpoint.until
	if until == "" {
		if now.After(sinceTime) {
			until = triggerPollISO(now)
		} else {
			until = triggerPollISO(sinceTime)
		}
	}
	untilTime, _ := linearTimestamp(until)
	since := startedTime
	overlap := sinceTime.Add(-linearOverlapMs * time.Millisecond)
	if overlap.After(since) {
		since = overlap
	}
	filter := map[string]any{"updatedAt": map[string]any{"gte": triggerPollISO(since), "lte": until}}
	if len(config.stateIDs) > 0 {
		filter["state"] = map[string]any{"id": map[string]any{"in": config.stateIDs}}
	}
	variables := map[string]any{"teamId": config.teamID, "filter": filter}
	if checkpoint.after != "" {
		variables["after"] = checkpoint.after
	}
	document := `query LinearIssueChanges($teamId: String!, $filter: IssueFilter!, $after: String) {
      team(id: $teamId) {
        id
        issues(first: 50, after: $after, orderBy: updatedAt, includeArchived: true, filter: $filter) {
          nodes { id identifier title url createdAt updatedAt state { id name type } }
          pageInfo { hasNextPage endCursor }
        }
      }
    }`
	data, err := e.query(ctx, req, document, variables)
	if err != nil {
		return nil, err
	}
	team, err := linearRequireTeam(data["team"], config.teamID)
	if err != nil {
		return nil, err
	}
	nodes, hasNextPage, endCursor, err := linearPage(team["issues"], linearPageSize)
	if err != nil {
		return nil, triggerPollTransient("Linear returned an invalid Issue page.")
	}
	if hasNextPage && (endCursor == "" || len(endCursor) > 4096 || endCursor == checkpoint.after || len(nodes) == 0) {
		return nil, triggerPollTransient("Linear returned an invalid continuation cursor.")
	}
	// The filter is fixed for the whole until window, so cursor pagination
	// cannot skip issues; same-millisecond repeats across polls are handled
	// by the id:updatedAt dedupeKey.
	events := make([]map[string]any, 0, len(nodes))
	for _, raw := range nodes {
		item, ok := providers.TriggerMap(raw)
		if !ok {
			return nil, triggerPollTransient("Linear returned an invalid Issue.")
		}
		id, _ := item["id"].(string)
		identifier, _ := item["identifier"].(string)
		title, _ := item["title"].(string)
		url, _ := item["url"].(string)
		createdAt, createdOK := linearTimestamp(item["createdAt"])
		updatedAt, updatedOK := linearTimestamp(item["updatedAt"])
		state, stateOK := providers.TriggerMap(item["state"])
		stateID, _ := state["id"].(string)
		stateName, _ := state["name"].(string)
		stateType, _ := state["type"].(string)
		if !linearUUIDPattern.MatchString(id) || identifier == "" || title == "" || url == "" ||
			!createdOK || !updatedOK || createdAt.After(updatedAt) ||
			updatedAt.Before(since) || updatedAt.After(untilTime) ||
			!stateOK || !linearUUIDPattern.MatchString(stateID) || stateName == "" || stateType == "" ||
			(len(config.stateIDs) > 0 && !containsString(config.stateIDs, stateID)) {
			return nil, triggerPollTransient("Linear returned an invalid Issue.")
		}
		events = append(events, triggerPollEvent(id+":"+stringValue(item["updatedAt"]), map[string]any{
			"id":         id,
			"identifier": identifier,
			"title":      title,
			"url":        url,
			"teamId":     config.teamID,
			"createdAt":  item["createdAt"],
			"updatedAt":  item["updatedAt"],
			"state":      map[string]any{"id": stateID, "name": stateName, "type": stateType},
		}))
	}
	if hasNextPage {
		return triggerPollOutputs(linearCheckpointMap(linearCheckpoint{
			startedAt: checkpoint.startedAt,
			since:     checkpoint.since,
			until:     until,
			after:     endCursor,
		}), events, 0, true), nil
	}
	return triggerPollOutputs(linearCheckpointMap(linearCheckpoint{
		startedAt: checkpoint.startedAt,
		since:     until,
	}), events, 0, false), nil
}
