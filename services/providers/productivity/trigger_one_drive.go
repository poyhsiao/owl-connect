package productivity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"app/services/contract"
	"app/services/providers"
)

// OneDriveTriggerExecutor implements one_drive.on_item_changed.
type OneDriveTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewOneDriveTriggerExecutor() *OneDriveTriggerExecutor {
	executor := &OneDriveTriggerExecutor{client: http.DefaultClient, baseURL: onedriveAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "one_drive",
		TriggerID: "one_drive.on_item_changed",
		Read:      executor.read,
	}
	return executor
}

func (e *OneDriveTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type oneDriveTriggerConfig struct {
	events          []string
	itemID          string
	itemTypes       []string
	maxItemsPerPoll int
	parentFolderID  string
}

type oneDriveTriggerCheckpoint struct {
	deltaToken   string
	lastPolledAt string
	pageToken    string
	scope        string
}

func oneDriveTriggerResolveConfig(config map[string]any) oneDriveTriggerConfig {
	itemID, _ := config["itemId"].(string)
	parentFolderID, _ := config["parentFolderId"].(string)
	return oneDriveTriggerConfig{
		events:          triggerPollStringSlice(config["events"]),
		itemID:          strings.TrimSpace(itemID),
		itemTypes:       triggerPollStringSlice(config["itemTypes"]),
		maxItemsPerPoll: triggerPollClampInt(config["maxItemsPerPoll"], 50, 1, 200),
		parentFolderID:  strings.TrimSpace(parentFolderID),
	}
}

func (e *OneDriveTriggerExecutor) get(ctx context.Context, req contract.TriggerExecuteRequest, endpoint string, query url.Values) (triggerPollResponse, error) {
	response, err := triggerPollCall(ctx, e.client, e.baseURL, req.Credentials, "OneDrive", http.MethodGet, endpoint, query, nil)
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("OneDrive proxy request to " + endpoint + " failed.")
	}
	return response, nil
}

func oneDriveTriggerSuccess(response triggerPollResponse, operation string) error {
	if response.Status >= 200 && response.Status < 300 {
		return nil
	}
	if response.Status == http.StatusUnauthorized || response.Status == http.StatusForbidden {
		return triggerPollConnection("OneDrive " + operation + " rejected the Connection.")
	}
	return triggerPollTransient(triggerPollMessage("OneDrive %s failed with status %d.", operation, response.Status))
}

func oneDriveTriggerDeltaSuccess(response triggerPollResponse) error {
	switch response.Status {
	case http.StatusGone:
		return triggerPollPermanent("OneDrive delta token expired; recreate the Trigger.")
	case http.StatusNotFound:
		return triggerPollPermanent("OneDrive is not provisioned for this account.")
	case http.StatusBadRequest:
		return triggerPollPermanent("OneDrive rejected the delta token; recreate the Trigger.")
	}
	return oneDriveTriggerSuccess(response, "delta list")
}

var oneDriveTriggerTokenPattern = regexp.MustCompile(`[?&]token=([^&#]+)`)

// Graph documents both (token='...') and (token=...) continuation forms.
var oneDriveTriggerParenTokenPattern = regexp.MustCompile(`\(token=(?:'([^']+)'|([^)\s]+))\)`)

func oneDriveTriggerParseToken(link string) (string, bool) {
	raw := ""
	if match := oneDriveTriggerTokenPattern.FindStringSubmatch(link); match != nil {
		raw = match[1]
	} else if match := oneDriveTriggerParenTokenPattern.FindStringSubmatch(link); match != nil {
		raw = match[1]
		if raw == "" {
			raw = match[2]
		}
	} else {
		return "", false
	}
	if decoded, err := url.PathUnescape(raw); err == nil && utf8.ValidString(decoded) {
		return decoded, true
	}
	return raw, true
}

func oneDriveTriggerRequireToken(link string) (string, error) {
	token, ok := oneDriveTriggerParseToken(link)
	if !ok {
		return "", triggerPollTransient("OneDrive delta link has no token.")
	}
	return token, nil
}

func oneDriveTriggerPage(response triggerPollResponse) (map[string]any, []map[string]any) {
	object, _ := providers.TriggerMap(response.Data)
	raw, _ := object["value"].([]any)
	items := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		if item, ok := providers.TriggerMap(entry); ok {
			items = append(items, item)
		}
	}
	return object, items
}

func (e *OneDriveTriggerExecutor) validateItem(ctx context.Context, req contract.TriggerExecuteRequest, field, id string) error {
	if id == "" {
		return nil
	}
	response, err := e.get(ctx, req, "/me/drive/items/"+url.PathEscape(id), url.Values{})
	if err != nil {
		return err
	}
	if response.Status == http.StatusBadRequest || response.Status == http.StatusNotFound {
		return triggerPollPermanent("OneDrive " + field + " does not identify an item in this drive.")
	}
	return oneDriveTriggerSuccess(response, field+" validation")
}

// oneDriveTriggerDeltaEndpoint scopes the feed to the configured folder
// when one is set: delta tombstones for items in that folder may omit
// parentReference, so a drive-wide feed cannot tell whether they belong
// to the folder, while the folder-scoped feed guarantees membership.
func oneDriveTriggerDeltaEndpoint(config oneDriveTriggerConfig) string {
	if config.parentFolderID != "" {
		return "/me/drive/items/" + url.PathEscape(config.parentFolderID) + "/delta"
	}
	return "/me/drive/root/delta"
}

func oneDriveTriggerScope(config oneDriveTriggerConfig) string {
	if config.parentFolderID == "" {
		return "root"
	}
	return "folder:" + config.parentFolderID
}

func (e *OneDriveTriggerExecutor) seed(ctx context.Context, req contract.TriggerExecuteRequest, config oneDriveTriggerConfig) (map[string]any, error) {
	if err := e.validateItem(ctx, req, "parentFolderId", config.parentFolderID); err != nil {
		return nil, err
	}
	if err := e.validateItem(ctx, req, "itemId", config.itemID); err != nil {
		return nil, err
	}
	response, err := e.get(ctx, req, oneDriveTriggerDeltaEndpoint(config), url.Values{"token": {"latest"}})
	if err != nil {
		return nil, err
	}
	if response.Status == http.StatusNotFound {
		return nil, triggerPollPermanent("OneDrive is not provisioned for this account.")
	}
	if err := oneDriveTriggerSuccess(response, "delta seeding"); err != nil {
		return nil, err
	}
	object, _ := providers.TriggerMap(response.Data)
	link, _ := object["@odata.deltaLink"].(string)
	token, ok := oneDriveTriggerParseToken(link)
	if !ok {
		return nil, triggerPollTransient("OneDrive delta seeding response has no delta token.")
	}
	return map[string]any{
		"deltaToken":   token,
		"lastPolledAt": triggerPollISO(providers.TriggerNow(req)),
		"scope":        oneDriveTriggerScope(config),
	}, nil
}

func oneDriveTriggerReadCheckpoint(value any) (oneDriveTriggerCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return oneDriveTriggerCheckpoint{}, triggerPollPermanent("OneDrive checkpoint is invalid; recreate the Trigger.")
	}
	deltaToken, _ := object["deltaToken"].(string)
	lastPolledAt, _ := object["lastPolledAt"].(string)
	if deltaToken == "" {
		return oneDriveTriggerCheckpoint{}, triggerPollPermanent("OneDrive checkpoint is invalid; recreate the Trigger.")
	}
	if _, valid := triggerPollTime(lastPolledAt); !valid {
		return oneDriveTriggerCheckpoint{}, triggerPollPermanent("OneDrive checkpoint is invalid; recreate the Trigger.")
	}
	pageToken, _ := object["pageToken"].(string)
	scope, _ := object["scope"].(string)
	if scope == "" {
		// Checkpoints written before delta feeds were folder-scoped carry a
		// drive-wide token; only a root-scoped trigger can keep using them.
		scope = "root"
	}
	return oneDriveTriggerCheckpoint{deltaToken: deltaToken, lastPolledAt: lastPolledAt, pageToken: pageToken, scope: scope}, nil
}

func oneDriveTriggerCheckpointMap(checkpoint oneDriveTriggerCheckpoint) map[string]any {
	out := map[string]any{"deltaToken": checkpoint.deltaToken, "lastPolledAt": checkpoint.lastPolledAt, "scope": checkpoint.scope}
	if checkpoint.pageToken != "" {
		out["pageToken"] = checkpoint.pageToken
	}
	return out
}

func oneDriveTriggerString(item map[string]any, key string) (string, bool) {
	text, ok := item[key].(string)
	return text, ok
}

func oneDriveTriggerNullableString(item map[string]any, key string) any {
	if text, ok := item[key].(string); ok {
		return text
	}
	return nil
}

func oneDriveTriggerItemType(item map[string]any) (string, bool) {
	if value, ok := item["file"]; ok && value != nil {
		return "file", true
	}
	if value, ok := item["folder"]; ok && value != nil {
		return "folder", true
	}
	if value, ok := item["deleted"]; ok && value != nil {
		return "file", true
	}
	return "", false
}

// oneDriveTriggerCreatedAtOrAfter mirrors the reference createdAfter,
// which classifies items created at or after the watermark as created.
func oneDriveTriggerCreatedAtOrAfter(value any, boundary string) bool {
	text, ok := value.(string)
	if !ok || text == "" {
		return false
	}
	created, ok := triggerPollTime(text)
	if !ok {
		return false
	}
	boundaryTime, ok := triggerPollTime(boundary)
	return ok && !created.Before(boundaryTime)
}

func oneDriveTriggerDeletedKey(deltaToken, id string) string {
	raw, _ := triggerPollCompactJSON([]any{"one-drive-deleted", deltaToken, id})
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func oneDriveTriggerEvent(id string, item map[string]any, change, itemType string, checkpoint oneDriveTriggerCheckpoint) map[string]any {
	dedupeKey := ""
	if item["deleted"] != nil {
		// Deleted items share one dedupe key per delta cycle; the next
		// delta token produces a fresh key.
		dedupeKey = oneDriveTriggerDeletedKey(checkpoint.deltaToken, id)
	} else {
		detail := "undefined"
		if text, ok := oneDriveTriggerString(item, "eTag"); ok {
			detail = text
		} else if text, ok := oneDriveTriggerString(item, "lastModifiedDateTime"); ok {
			detail = text
		}
		dedupeKey = id + ":" + detail
	}
	fileInfo, _ := providers.TriggerMap(item["file"])
	fileSystemInfo, _ := providers.TriggerMap(item["fileSystemInfo"])
	parentReference, _ := providers.TriggerMap(item["parentReference"])
	created := oneDriveTriggerNullableString(item, "createdDateTime")
	if created == nil {
		created = oneDriveTriggerNullableString(fileSystemInfo, "createdDateTime")
	}
	modified := oneDriveTriggerNullableString(item, "lastModifiedDateTime")
	if modified == nil {
		modified = oneDriveTriggerNullableString(fileSystemInfo, "lastModifiedDateTime")
	}
	var size any
	if value, ok := item["size"]; ok && value != nil {
		size = value
	}
	return triggerPollEvent(dedupeKey, map[string]any{
		"changeType":           change,
		"createdDateTime":      created,
		"driveId":              oneDriveTriggerNullableString(parentReference, "driveId"),
		"eTag":                 oneDriveTriggerNullableString(item, "eTag"),
		"itemId":               id,
		"itemType":             itemType,
		"lastModifiedDateTime": modified,
		"mimeType":             oneDriveTriggerNullableString(fileInfo, "mimeType"),
		"name":                 stringValue(item["name"]),
		"parentFolderId":       oneDriveTriggerNullableString(parentReference, "id"),
		"size":                 size,
		"webUrl":               stringValue(item["webUrl"]),
	})
}

func (e *OneDriveTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := oneDriveTriggerResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.seed(ctx, req, config)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	checkpoint, err := oneDriveTriggerReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	if checkpoint.scope != oneDriveTriggerScope(config) {
		seeded, err := e.seed(ctx, req, config)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(seeded, nil, 0, false), nil
	}
	token := checkpoint.deltaToken
	if checkpoint.pageToken != "" {
		token = checkpoint.pageToken
	}
	pageSize := min(config.maxItemsPerPoll, maximumPollEventsPerPage)
	response, err := e.get(ctx, req, oneDriveTriggerDeltaEndpoint(config), url.Values{
		"$top":  {strconv.Itoa(pageSize)},
		"token": {token},
	})
	if err != nil {
		return nil, err
	}
	if err := oneDriveTriggerDeltaSuccess(response); err != nil {
		return nil, err
	}
	object, items := oneDriveTriggerPage(response)
	byID := make(map[string]map[string]any, len(items))
	order := make([]string, 0, len(items))
	for _, item := range items {
		id, _ := item["id"].(string)
		if id == "" {
			continue
		}
		if _, seen := byID[id]; !seen {
			order = append(order, id)
		}
		byID[id] = item
	}
	now := triggerPollISO(providers.TriggerNow(req))
	var next oneDriveTriggerCheckpoint
	hasMore := false
	if link, ok := object["@odata.deltaLink"].(string); ok && link != "" {
		newToken, err := oneDriveTriggerRequireToken(link)
		if err != nil {
			return nil, err
		}
		next = oneDriveTriggerCheckpoint{deltaToken: newToken, lastPolledAt: now, scope: checkpoint.scope}
	} else if link, ok := object["@odata.nextLink"].(string); ok && link != "" {
		pageToken, err := oneDriveTriggerRequireToken(link)
		if err != nil {
			return nil, err
		}
		next = oneDriveTriggerCheckpoint{deltaToken: checkpoint.deltaToken, lastPolledAt: checkpoint.lastPolledAt, pageToken: pageToken, scope: checkpoint.scope}
		hasMore = true
	} else {
		return nil, triggerPollTransient("OneDrive delta response has no continuation link.")
	}
	events := make([]map[string]any, 0, len(order))
	filtered := 0
	for _, id := range order {
		item := byID[id]
		if item["root"] != nil {
			continue
		}
		itemType, ok := oneDriveTriggerItemType(item)
		if !ok {
			continue
		}
		change := "updated"
		if item["deleted"] != nil {
			change = "deleted"
		} else if oneDriveTriggerCreatedAtOrAfter(item["createdDateTime"], checkpoint.lastPolledAt) {
			change = "created"
		}
		if !containsString(config.events, change) || !containsString(config.itemTypes, itemType) {
			filtered++
			continue
		}
		parent, _ := providers.TriggerMap(item["parentReference"])
		parentID := stringValue(parent["id"])
		// A parentless tombstone from the folder-scoped feed is in scope by
		// construction; every other item must name the configured parent.
		if config.parentFolderID != "" && parentID != config.parentFolderID && (item["deleted"] == nil || parentID != "") {
			filtered++
			continue
		}
		if config.itemID != "" && id != config.itemID {
			filtered++
			continue
		}
		events = append(events, oneDriveTriggerEvent(id, item, change, itemType, checkpoint))
	}
	return triggerPollOutputs(oneDriveTriggerCheckpointMap(next), events, filtered, hasMore), nil
}
