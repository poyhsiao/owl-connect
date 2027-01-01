package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	googleDriveChannelLifetime   = 7*24*time.Hour - time.Hour
	googleDriveChannelRenewalLea = time.Hour
	googleDriveCreatingGrace     = time.Minute
	googleDriveRetry             = time.Minute
	googleDriveMaxUnresolved     = 2
	googleDriveUnresolvedWindow  = 10 * time.Minute
)

const googleDriveChangeFields = "nextPageToken,newStartPageToken,changes(fileId,kind,changeType,removed,time,driveId,file(id,name,mimeType,webViewLink,createdTime,modifiedTime,size,driveId,parents,shared,starred,trashed))"

// GoogledriveTriggerExecutor handles googledrive.changes_detected,
// googledrive.watch_changes and googledrive.on_file_change operations.
type GoogledriveTriggerExecutor struct {
	client            *http.Client
	baseURL           string
	detectedTrigger   *providers.TriggerExecutor
	watchTrigger      *providers.TriggerExecutor
	fileChangeTrigger *providers.TriggerExecutor
}

func NewGoogledriveTriggerExecutor() *GoogledriveTriggerExecutor {
	executor := &GoogledriveTriggerExecutor{client: http.DefaultClient, baseURL: googledriveAPIBaseURL}
	executor.detectedTrigger = &providers.TriggerExecutor{
		Service:   "googledrive",
		TriggerID: "googledrive.changes_detected",
		Reconcile: executor.reconcile,
		Receive:   executor.receiveDetected,
	}
	executor.watchTrigger = &providers.TriggerExecutor{
		Service:   "googledrive",
		TriggerID: "googledrive.watch_changes",
		Reconcile: executor.reconcile,
		Read:      executor.readWatch,
		Receive:   executor.receiveWatch,
	}
	executor.fileChangeTrigger = &providers.TriggerExecutor{
		Service:   "googledrive",
		TriggerID: "googledrive.on_file_change",
		Read:      executor.readFileChange,
	}
	return executor
}

func (e *GoogledriveTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	if req.TriggerID == "googledrive.watch_changes" {
		return e.watchTrigger.Execute(ctx, req)
	}
	if req.TriggerID == "googledrive.on_file_change" {
		return e.fileChangeTrigger.Execute(ctx, req)
	}
	return e.detectedTrigger.Execute(ctx, req)
}

func (e *GoogledriveTriggerExecutor) SupportedTriggerIDs() []string {
	return []string{"googledrive.changes_detected", "googledrive.watch_changes", "googledrive.on_file_change"}
}

type googleDriveChannel struct {
	CreatedAt  string
	Expiration string
	ID         string
	ResourceID *string
	State      string
}

func (c googleDriveChannel) toMap() map[string]any {
	out := map[string]any{
		"createdAt":  c.CreatedAt,
		"expiration": c.Expiration,
		"id":         c.ID,
		"state":      c.State,
	}
	if c.ResourceID != nil {
		out["resourceId"] = *c.ResourceID
	}
	return out
}

func googleDriveParseTime(value string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return parsed, err == nil
}

func googleDriveFormatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func googleDrivePermanent(message string) error {
	return contract.Errorf(contract.ErrInvalidInput, "%s", message)
}

func googleDriveTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func googleDriveRequireState(state *contract.TriggerState) error {
	if state == nil {
		return googleDrivePermanent("Google Drive Integration state is missing.")
	}
	return nil
}

func googleDriveReadChannels(state *contract.TriggerState) ([]googleDriveChannel, error) {
	if err := googleDriveRequireState(state); err != nil {
		return nil, err
	}
	if state.Subscription == nil {
		return []googleDriveChannel{}, nil
	}
	raw, present := state.Subscription["channels"]
	if !present {
		// The runtime initializes subscription to {}; treat a missing key as
		// the reference initialState {channels: []}.
		return []googleDriveChannel{}, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, googleDrivePermanent("Google Drive channel state is invalid.")
	}
	channels := make([]googleDriveChannel, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		record, recordOK := providers.TriggerMap(item)
		createdAt, createdOK := record["createdAt"].(string)
		expiration, expirationOK := record["expiration"].(string)
		id, idOK := record["id"].(string)
		stateValue, stateOK := record["state"].(string)
		_, createdParsed := googleDriveParseTime(createdAt)
		_, expirationParsed := googleDriveParseTime(expiration)
		resourceIDValid := record["resourceId"] == nil
		resourceID, isString := record["resourceId"].(string)
		if isString {
			resourceIDValid = true
		}
		validState := stateValue == "active" || stateValue == "creating" || stateValue == "retiring" || stateValue == "stopping"
		if !recordOK || !createdOK || !createdParsed || !expirationOK || !expirationParsed || !idOK || !stateOK || !validState || !resourceIDValid {
			return nil, googleDrivePermanent("Google Drive channel fields are invalid.")
		}
		channel := googleDriveChannel{CreatedAt: createdAt, Expiration: expiration, ID: id, State: stateValue}
		if isString {
			value := resourceID
			channel.ResourceID = &value
		}
		if seen[id] {
			return nil, googleDrivePermanent("Google Drive channel IDs are duplicated.")
		}
		seen[id] = true
		channels = append(channels, channel)
	}
	return channels, nil
}

func googleDriveWithoutChannel(channels []googleDriveChannel, id string) []googleDriveChannel {
	remaining := []googleDriveChannel{}
	for _, candidate := range channels {
		if candidate.ID != id {
			remaining = append(remaining, candidate)
		}
	}
	return remaining
}

func googleDriveSaveChannels(state *contract.TriggerState, channels []googleDriveChannel, at time.Time) error {
	values := make([]any, 0, len(channels))
	for _, channel := range channels {
		values = append(values, channel.toMap())
	}
	if state.SaveSubscription != nil {
		return state.SaveSubscription(map[string]any{"channels": values}, at)
	}
	return nil
}

func googleDriveNextReconcileAt(channels []googleDriveChannel, now time.Time) time.Time {
	next := now.Add(googleDriveRetry)
	for index, channel := range channels {
		var candidate time.Time
		switch channel.State {
		case "active":
			expiration, _ := googleDriveParseTime(channel.Expiration)
			candidate = expiration.Add(-googleDriveChannelRenewalLea)
		case "creating":
			createdAt, _ := googleDriveParseTime(channel.CreatedAt)
			candidate = createdAt.Add(googleDriveCreatingGrace)
		default:
			if channel.ResourceID == nil {
				candidate, _ = googleDriveParseTime(channel.Expiration)
			} else {
				candidate = now.Add(googleDriveRetry)
			}
		}
		if index == 0 || candidate.Before(next) {
			next = candidate
		}
	}
	if next.Before(now) {
		return now
	}
	return next
}

type googleDriveChangesConfig struct {
	driveID                   *string
	includeCorpusRemovals     bool
	includeItemsFromAllDrives bool
	includeRemoved            bool
	pageSize                  int
	restrictToMyDrive         bool
}

// includeAllDrives mirrors the reference: a configured shared drive always
// reads with includeItemsFromAllDrives=true.
func (c googleDriveChangesConfig) includeAllDrives() bool {
	if c.driveID != nil {
		return true
	}
	return c.includeItemsFromAllDrives
}

func googleDriveBoolValue(config map[string]any, key string, fallback bool) bool {
	if value, ok := config[key].(bool); ok {
		return value
	}
	return fallback
}

func googleDriveResolveConfig(req contract.TriggerExecuteRequest) googleDriveChangesConfig {
	config := providers.TriggerInputConfig(req)
	resolved := googleDriveChangesConfig{
		includeCorpusRemovals:     googleDriveBoolValue(config, "includeCorpusRemovals", false),
		includeItemsFromAllDrives: googleDriveBoolValue(config, "includeItemsFromAllDrives", true),
		includeRemoved:            googleDriveBoolValue(config, "includeRemoved", true),
		pageSize:                  100,
		restrictToMyDrive:         googleDriveBoolValue(config, "restrictToMyDrive", false),
	}
	if value, ok := config["driveId"].(string); ok {
		copyValue := value
		resolved.driveID = &copyValue
	}
	if pageSize, ok := providers.TriggerInt64(config["pageSize"]); ok && pageSize > 0 {
		resolved.pageSize = int(pageSize)
	}
	return resolved
}

func googleDriveOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok && text != ""
}

func googleDriveCheckpointPageToken(value any) (string, error) {
	record, ok := providers.TriggerMap(value)
	token, tokenOK := googleDriveOptionalString(record["pageToken"])
	if !ok || !tokenOK {
		return "", googleDrivePermanent("Google Drive checkpoint pageToken is missing.")
	}
	return token, nil
}

func googleDriveChannelToken(secret, channelID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("google-drive-channel/v1/" + channelID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func googleDriveEpoch(value any) (string, bool) {
	var millis float64
	switch typed := value.(type) {
	case float64:
		millis = typed
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			return "", false
		}
		millis = parsed
	default:
		return "", false
	}
	if millis <= 0 {
		return "", false
	}
	return googleDriveFormatTime(time.UnixMilli(int64(millis))), true
}

func googleDriveReason(data any) string {
	record, ok := providers.TriggerMap(data)
	if !ok {
		return ""
	}
	errRecord, _ := providers.TriggerMap(record["error"])
	if errorsList, ok := errRecord["errors"].([]any); ok && len(errorsList) > 0 {
		first, _ := providers.TriggerMap(errorsList[0])
		if reason, ok := first["reason"].(string); ok {
			return reason
		}
	}
	if status, ok := errRecord["status"].(string); ok {
		return status
	}
	return ""
}

func googleDriveFailure(data any, status int, operation string) error {
	reason := googleDriveReason(data)
	if status == http.StatusUnauthorized || (status == http.StatusForbidden && !strings.Contains(strings.ToLower(reason), "ratelimit")) {
		return contract.Errorf(contract.ErrTriggerConnectionError, "Google Drive %s requires Connection reauthorization.", operation)
	}
	if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 {
		return googleDriveTransient(fmt.Sprintf("Google Drive %s is temporarily unavailable.", operation))
	}
	suffix := "."
	if reason != "" {
		suffix = " with " + reason + "."
	}
	return googleDrivePermanent(fmt.Sprintf("Google Drive %s rejected the subscription%s", operation, suffix))
}

func (e *GoogledriveTriggerExecutor) callRaw(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, int, error) {
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Drive")
	if err != nil {
		return nil, 0, err
	}
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Drive", providers.OAuth2TokenExchange{URL: tokenEndpoint}, credential)
	if err != nil {
		return nil, 0, err
	}
	secrets := append(append([]string(nil), credential.Secrets()...), token)
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, providers.ProviderRedactAll(googleDriveTransient("Google Drive proxy request failed."), secrets...)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status >= 200 && status < 300 {
				return nil, status, providers.ProviderRedactAll(parseErr, secrets...)
			}
		} else {
			data = parsed
		}
	}
	return data, status, nil
}

func (e *GoogledriveTriggerExecutor) request(ctx context.Context, req contract.TriggerExecuteRequest, operation, method, path string, query url.Values, body any) (map[string]any, error) {
	data, status, err := e.callRaw(ctx, req, method, path, query, body)
	if err != nil {
		return nil, err
	}
	record, ok := providers.TriggerMap(data)
	if status >= 200 && status < 300 && ok {
		return record, nil
	}
	return nil, googleDriveFailure(data, status, operation)
}

func (e *GoogledriveTriggerExecutor) startPageToken(ctx context.Context, req contract.TriggerExecuteRequest) (string, error) {
	config := googleDriveResolveConfig(req)
	query := url.Values{}
	if config.driveID != nil {
		query.Set("driveId", *config.driveID)
	}
	query.Set("supportsAllDrives", "true")
	result, err := e.request(ctx, req, "changes.getStartPageToken", http.MethodGet, "/changes/startPageToken", query, nil)
	if err != nil {
		return "", err
	}
	token, ok := googleDriveOptionalString(result["startPageToken"])
	if !ok {
		return "", googleDriveTransient("Google Drive startPageToken response is invalid.")
	}
	return token, nil
}

type googleDriveChangesPage struct {
	changes    []any
	checkpoint map[string]any
	dedupeKey  string
	hasMore    bool
}

func (e *GoogledriveTriggerExecutor) readChanges(ctx context.Context, req contract.TriggerExecuteRequest, cursor any) (googleDriveChangesPage, error) {
	config := googleDriveResolveConfig(req)
	pageToken, err := googleDriveCheckpointPageToken(cursor)
	if err != nil {
		return googleDriveChangesPage{}, err
	}
	query := url.Values{}
	if config.driveID != nil {
		query.Set("driveId", *config.driveID)
	}
	query.Set("fields", googleDriveChangeFields)
	query.Set("includeCorpusRemovals", strconv.FormatBool(config.includeCorpusRemovals))
	query.Set("includeItemsFromAllDrives", strconv.FormatBool(config.includeAllDrives()))
	query.Set("includeRemoved", strconv.FormatBool(config.includeCorpusRemovals || config.includeRemoved))
	query.Set("pageSize", strconv.Itoa(config.pageSize))
	query.Set("pageToken", pageToken)
	query.Set("restrictToMyDrive", strconv.FormatBool(config.restrictToMyDrive))
	query.Set("supportsAllDrives", "true")
	result, err := e.request(ctx, req, "changes.list", http.MethodGet, "/changes", query, nil)
	if err != nil {
		return googleDriveChangesPage{}, err
	}
	for _, field := range []string{"nextPageToken", "newStartPageToken"} {
		if value, present := result[field]; present {
			if _, ok := googleDriveOptionalString(value); !ok {
				return googleDriveChangesPage{}, googleDriveTransient(fmt.Sprintf("Google Drive changes response contains an invalid %s.", field))
			}
		}
	}
	nextPageToken, _ := googleDriveOptionalString(result["nextPageToken"])
	newStartPageToken, _ := googleDriveOptionalString(result["newStartPageToken"])
	nextCheckpoint := nextPageToken
	if nextCheckpoint == "" {
		nextCheckpoint = newStartPageToken
	}
	if nextCheckpoint == "" {
		return googleDriveChangesPage{}, googleDriveTransient("Google Drive changes response is missing its next checkpoint.")
	}
	changes := []any{}
	if rawChanges, present := result["changes"]; present && rawChanges != nil {
		items, ok := rawChanges.([]any)
		if !ok {
			return googleDriveChangesPage{}, googleDriveTransient("Google Drive changes response contains invalid changes.")
		}
		for _, item := range items {
			if _, ok := providers.TriggerMap(item); !ok {
				return googleDriveChangesPage{}, googleDriveTransient("Google Drive changes response contains invalid changes.")
			}
		}
		changes = items
	}
	if nextPageToken != "" && nextPageToken == pageToken {
		return googleDriveChangesPage{}, googleDriveTransient("Google Drive changes continuation did not advance.")
	}
	driveKey := "my-drive"
	if config.driveID != nil {
		driveKey = *config.driveID
	}
	return googleDriveChangesPage{
		changes:    changes,
		checkpoint: map[string]any{"pageToken": nextCheckpoint},
		dedupeKey:  driveKey + ":" + pageToken,
		hasMore:    nextPageToken != "",
	}, nil
}

func (e *GoogledriveTriggerExecutor) stopChannel(ctx context.Context, req contract.TriggerExecuteRequest, channel googleDriveChannel) error {
	resourceID := ""
	if channel.ResourceID != nil {
		resourceID = *channel.ResourceID
	}
	data, status, err := e.callRaw(ctx, req, http.MethodPost, "/channels/stop", nil, map[string]any{"id": channel.ID, "resourceId": resourceID})
	if err != nil {
		return err
	}
	if (status >= 200 && status < 300) || status == http.StatusNotFound {
		return nil
	}
	return googleDriveFailure(data, status, "channels.stop")
}

func (e *GoogledriveTriggerExecutor) stopRetiring(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState, channels []googleDriveChannel, now time.Time) ([]googleDriveChannel, error) {
	for _, channel := range channels {
		if (channel.State != "retiring" && channel.State != "stopping") || channel.ResourceID == nil {
			continue
		}
		stopping := make([]googleDriveChannel, 0, len(channels))
		for _, candidate := range channels {
			if candidate.ID == channel.ID {
				candidate.State = "stopping"
			}
			stopping = append(stopping, candidate)
		}
		if err := googleDriveSaveChannels(state, stopping, now.Add(googleDriveRetry)); err != nil {
			return nil, err
		}
		if err := e.stopChannel(ctx, req, channel); err != nil {
			return nil, err
		}
		channels = googleDriveWithoutChannel(stopping, channel.ID)
		if err := googleDriveSaveChannels(state, channels, now); err != nil {
			return nil, err
		}
	}
	return channels, nil
}

func (e *GoogledriveTriggerExecutor) retire(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState, channels []googleDriveChannel, now time.Time) (any, error) {
	needsRetire := false
	for _, channel := range channels {
		if channel.State == "active" || channel.State == "creating" {
			needsRetire = true
			break
		}
	}
	if needsRetire {
		for index := range channels {
			channels[index].State = "retiring"
		}
		if err := googleDriveSaveChannels(state, channels, now); err != nil {
			return nil, err
		}
	}
	channels, err := e.stopRetiring(ctx, req, state, channels, now)
	if err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		return map[string]any{"outcome": "ready"}, nil
	}
	if err := googleDriveSaveChannels(state, channels, googleDriveNextReconcileAt(channels, now)); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "pending"}, nil
}

func (e *GoogledriveTriggerExecutor) watch(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState, channels []googleDriveChannel, now time.Time) (any, error) {
	config := googleDriveResolveConfig(req)
	var pageToken string
	if state.Checkpoint == nil {
		token, err := e.startPageToken(ctx, req)
		if err != nil {
			return nil, err
		}
		pageToken = token
		if state.SaveCheckpoint != nil {
			if err := state.SaveCheckpoint(map[string]any{"pageToken": pageToken}); err != nil {
				return nil, err
			}
		}
	} else {
		token, err := googleDriveCheckpointPageToken(state.Checkpoint)
		if err != nil {
			return nil, err
		}
		pageToken = token
	}
	channel := googleDriveChannel{
		CreatedAt:  googleDriveFormatTime(now),
		Expiration: googleDriveFormatTime(now.Add(googleDriveChannelLifetime)),
		ID:         providers.RandomUUID(),
		State:      "creating",
	}
	channels = append(channels, channel)
	if err := googleDriveSaveChannels(state, channels, now.Add(googleDriveCreatingGrace)); err != nil {
		return nil, err
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	expirationParsed, _ := googleDriveParseTime(channel.Expiration)
	query := url.Values{}
	if config.driveID != nil {
		query.Set("driveId", *config.driveID)
	}
	query.Set("includeItemsFromAllDrives", strconv.FormatBool(config.includeAllDrives()))
	query.Set("pageToken", pageToken)
	query.Set("restrictToMyDrive", strconv.FormatBool(config.restrictToMyDrive))
	query.Set("supportsAllDrives", "true")
	data, status, err := e.callRaw(ctx, req, http.MethodPost, "/changes/watch", query, map[string]any{
		"address":    endpointURL,
		"expiration": strconv.FormatInt(expirationParsed.UnixMilli(), 10),
		"id":         channel.ID,
		"token":      googleDriveChannelToken(callbackSecret, channel.ID),
		"type":       "web_hook",
	})
	if err != nil {
		if providers.TriggerPermanentError(err) || isGoogleDriveConnectionError(err) {
			_ = googleDriveSaveChannels(state, googleDriveWithoutChannel(channels, channel.ID), now)
		}
		return nil, err
	}
	result, isRecord := providers.TriggerMap(data)
	if !(status >= 200 && status < 300 && isRecord) {
		if status >= 400 && status < 500 && status != http.StatusRequestTimeout {
			if err := googleDriveSaveChannels(state, googleDriveWithoutChannel(channels, channel.ID), now); err != nil {
				return nil, err
			}
		}
		return nil, googleDriveFailure(data, status, "changes.watch")
	}
	resourceID, resourceOK := googleDriveOptionalString(result["resourceId"])
	if !resourceOK {
		return nil, googleDriveTransient("Google Drive changes.watch response is missing resourceId.")
	}
	expiration := channel.Expiration
	if epoch, ok := googleDriveEpoch(result["expiration"]); ok {
		expiration = epoch
	}
	for index := range channels {
		if channels[index].ID == channel.ID {
			channels[index].Expiration = expiration
			value := resourceID
			channels[index].ResourceID = &value
			channels[index].State = "active"
		} else if channels[index].State == "active" {
			channels[index].State = "retiring"
		}
	}
	if err := googleDriveSaveChannels(state, channels, googleDriveNextReconcileAt(channels, now)); err != nil {
		return nil, err
	}
	channels, err = e.stopRetiring(ctx, req, state, channels, now)
	if err != nil {
		return map[string]any{"outcome": "ready"}, nil
	}
	if err := googleDriveSaveChannels(state, channels, googleDriveNextReconcileAt(channels, now)); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func isGoogleDriveConnectionError(err error) bool {
	var runtimeErr *contract.RuntimeError
	return errors.As(err, &runtimeErr) && runtimeErr.Code == contract.ErrTriggerConnectionError.Code
}

func (e *GoogledriveTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if err := googleDriveRequireState(state); err != nil {
		return nil, err
	}
	now := providers.TriggerNow(req)
	channels, err := googleDriveReadChannels(state)
	if err != nil {
		return nil, err
	}
	current := []googleDriveChannel{}
	for _, channel := range channels {
		if expiration, ok := googleDriveParseTime(channel.Expiration); ok && expiration.After(now) {
			current = append(current, channel)
		}
	}
	if len(current) != len(channels) {
		channels = current
		if err := googleDriveSaveChannels(state, channels, now); err != nil {
			return nil, err
		}
	}
	if !providers.TriggerReconcileActive(req) {
		return e.retire(ctx, req, state, channels, now)
	}
	var adopted *googleDriveChannel
	creatingWithResource := []googleDriveChannel{}
	for _, channel := range channels {
		if channel.State == "creating" && channel.ResourceID != nil {
			creatingWithResource = append(creatingWithResource, channel)
		}
	}
	sort.Slice(creatingWithResource, func(i, j int) bool {
		left, _ := googleDriveParseTime(creatingWithResource[i].CreatedAt)
		right, _ := googleDriveParseTime(creatingWithResource[j].CreatedAt)
		return right.Before(left)
	})
	if len(creatingWithResource) > 0 {
		adopted = &creatingWithResource[0]
		for index := range channels {
			if channels[index].ID == adopted.ID {
				channels[index].State = "active"
			} else {
				channels[index].State = "retiring"
			}
		}
		if err := googleDriveSaveChannels(state, channels, now); err != nil {
			return nil, err
		}
	}
	stale := map[string]bool{}
	for _, channel := range channels {
		if channel.State != "creating" {
			continue
		}
		createdAt, _ := googleDriveParseTime(channel.CreatedAt)
		if !createdAt.Add(googleDriveCreatingGrace).After(now) {
			stale[channel.ID] = true
		}
	}
	if len(stale) > 0 {
		for index := range channels {
			if stale[channels[index].ID] {
				channels[index].State = "retiring"
			}
		}
		if err := googleDriveSaveChannels(state, channels, now); err != nil {
			return nil, err
		}
	}
	findActive := func() *googleDriveChannel {
		for index := range channels {
			if channels[index].State == "active" {
				return &channels[index]
			}
		}
		return nil
	}
	pendingOrReady := func() any {
		if findActive() == nil {
			return map[string]any{"outcome": "pending"}
		}
		return map[string]any{"outcome": "ready"}
	}
	if findActive() != nil {
		stopped, err := e.stopRetiring(ctx, req, state, channels, now)
		if err != nil {
			return map[string]any{"outcome": "ready"}, nil
		}
		channels = stopped
		if activeChannel := findActive(); activeChannel != nil {
			expiration, _ := googleDriveParseTime(activeChannel.Expiration)
			if expiration.Add(-googleDriveChannelRenewalLea).After(now) {
				if err := googleDriveSaveChannels(state, channels, googleDriveNextReconcileAt(channels, now)); err != nil {
					return nil, err
				}
				return map[string]any{"outcome": "ready"}, nil
			}
		}
	}
	hasCreating := false
	for _, channel := range channels {
		if channel.State == "creating" {
			hasCreating = true
			break
		}
	}
	if hasCreating {
		if err := googleDriveSaveChannels(state, channels, googleDriveNextReconcileAt(channels, now)); err != nil {
			return nil, err
		}
		return pendingOrReady(), nil
	}
	retryTimes := []time.Time{}
	for _, channel := range channels {
		if channel.ResourceID != nil {
			continue
		}
		expiration, _ := googleDriveParseTime(channel.Expiration)
		createdAt, _ := googleDriveParseTime(channel.CreatedAt)
		retryAt := createdAt.Add(googleDriveUnresolvedWindow)
		if expiration.Before(retryAt) {
			retryAt = expiration
		}
		if retryAt.After(now) {
			retryTimes = append(retryTimes, retryAt)
		}
	}
	if len(retryTimes) >= googleDriveMaxUnresolved {
		sort.Slice(retryTimes, func(i, j int) bool { return retryTimes[i].Before(retryTimes[j]) })
		if err := googleDriveSaveChannels(state, channels, retryTimes[0]); err != nil {
			return nil, err
		}
		return pendingOrReady(), nil
	}
	return e.watch(ctx, req, state, channels, now)
}

// googleDriveNotificationKind is the internal outcome of channel verification.
type googleDriveNotificationKind string

const (
	googleDriveNotifyRespondIgnored googleDriveNotificationKind = "respond404"
	googleDriveNotifyIgnored        googleDriveNotificationKind = "ignored"
	googleDriveNotifyWake           googleDriveNotificationKind = "wake"
)

func (e *GoogledriveTriggerExecutor) receiveNotification(req contract.TriggerExecuteRequest, state *contract.TriggerState) (googleDriveNotificationKind, error) {
	if err := googleDriveRequireState(state); err != nil {
		return "", err
	}
	headers := providers.TriggerInputStringMap(req, "headers")
	channelID, hasChannel := headers["x-goog-channel-id"]
	resourceID, hasResource := headers["x-goog-resource-id"]
	resourceState, hasState := headers["x-goog-resource-state"]
	token, hasToken := headers["x-goog-channel-token"]
	if !hasChannel || !hasResource || !hasState || !hasToken {
		return googleDriveNotifyRespondIgnored, nil
	}
	channels, err := googleDriveReadChannels(state)
	if err != nil {
		return "", err
	}
	now := providers.TriggerNow(req)
	var found *googleDriveChannel
	foundIndex := -1
	for index := range channels {
		expiration, _ := googleDriveParseTime(channels[index].Expiration)
		if channels[index].ID == channelID && expiration.After(now) {
			found = &channels[index]
			foundIndex = index
			break
		}
	}
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	if found == nil || !providers.TriggerSameSecret(token, googleDriveChannelToken(callbackSecret, channelID)) ||
		(found.ResourceID != nil && *found.ResourceID != resourceID) {
		return googleDriveNotifyRespondIgnored, nil
	}
	if found.ResourceID == nil {
		value := resourceID
		channels[foundIndex].ResourceID = &value
		if err := googleDriveSaveChannels(state, channels, now); err != nil {
			return "", err
		}
	}
	if resourceState != "sync" && resourceState != "change" {
		return googleDriveNotifyIgnored, nil
	}
	return googleDriveNotifyWake, nil
}

func googleDriveNormalizeChange(change map[string]any, notification map[string]any) map[string]any {
	driveID, _ := googleDriveOptionalString(change["driveId"])
	fileID, _ := googleDriveOptionalString(change["fileId"])
	timeValue, _ := googleDriveOptionalString(change["time"])
	changeType, _ := googleDriveOptionalString(change["changeType"])
	removed := change["removed"] == true
	fileValue, fileOK := providers.TriggerMap(change["file"])
	var file any
	if fileOK {
		file = fileValue
	}
	valueOrNull := func(value string) any {
		if value == "" {
			return nil
		}
		return value
	}
	status := "present"
	if removed {
		status = "removed"
	}
	orDefault := func(value, fallback string) string {
		if value == "" {
			return fallback
		}
		return value
	}
	return map[string]any{
		"changeId":     strings.Join([]string{orDefault(driveID, "my-drive"), orDefault(fileID, "unknown-file"), orDefault(timeValue, "unknown-time"), orDefault(changeType, "unknown-change"), status}, ":"),
		"changeType":   valueOrNull(changeType),
		"driveId":      valueOrNull(driveID),
		"file":         file,
		"fileId":       valueOrNull(fileID),
		"notification": notification,
		"removed":      removed,
		"time":         valueOrNull(timeValue),
	}
}

func googleDriveHeaderOrNull(req contract.TriggerExecuteRequest, name string) any {
	headers := providers.TriggerInputStringMap(req, "headers")
	if value, present := headers[strings.ToLower(name)]; present {
		return value
	}
	return nil
}

func (e *GoogledriveTriggerExecutor) receiveDetected(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	kind, err := e.receiveNotification(req, state)
	if err != nil {
		return nil, err
	}
	if kind == googleDriveNotifyRespondIgnored {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	if kind == googleDriveNotifyIgnored {
		return providers.TriggerReceiveIgnored("Google Drive notification state is not actionable."), nil
	}
	page, err := e.readChanges(ctx, req, state.Checkpoint)
	if err != nil {
		return nil, err
	}
	if state.SaveCheckpoint != nil {
		if err := state.SaveCheckpoint(page.checkpoint); err != nil {
			return nil, err
		}
	}
	changedTypes := []string{}
	for _, part := range strings.Split(providers.TriggerInputHeader(req, "x-goog-changed"), ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			changedTypes = append(changedTypes, trimmed)
		}
	}
	notification := map[string]any{
		"changedTypes":  changedTypes,
		"messageNumber": googleDriveHeaderOrNull(req, "x-goog-message-number"),
		"resourceState": providers.TriggerInputHeader(req, "x-goog-resource-state"),
		"resourceUri":   googleDriveHeaderOrNull(req, "x-goog-resource-uri"),
	}
	events := make([]any, 0, len(page.changes))
	for _, raw := range page.changes {
		change, _ := providers.TriggerMap(raw)
		events = append(events, googleDriveNormalizeChange(change, notification))
	}
	result := map[string]any{
		"checkpoint": page.checkpoint,
		"continue":   page.hasMore,
		"dedupeKey":  page.dedupeKey,
	}
	if len(events) == 0 {
		result["outcome"] = "ignored"
		result["reason"] = "Google Drive change page is empty."
		return result, nil
	}
	result["outcome"] = "event"
	result["outputs"] = map[string]any{"events": events}
	return result, nil
}

func (e *GoogledriveTriggerExecutor) receiveWatch(_ context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	kind, err := e.receiveNotification(req, state)
	if err != nil {
		return nil, err
	}
	if kind == googleDriveNotifyRespondIgnored {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	if kind == googleDriveNotifyIgnored {
		return providers.TriggerReceiveIgnored("Google Drive notification state is not actionable."), nil
	}
	return map[string]any{"outcome": "wake"}, nil
}

// googleDriveReadCheckpoint resolves the read cursor from either input
// shape: the /execute read operation passes checkpoint as a value, while
// background polling passes the persisted checkpoint JSON as cursor.
func googleDriveReadCheckpoint(req contract.TriggerExecuteRequest) any {
	if checkpoint := req.Input["checkpoint"]; checkpoint != nil {
		return checkpoint
	}
	cursor := req.Input["cursor"]
	text, ok := cursor.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return cursor
	}
	var decoded any
	if err := json.Unmarshal([]byte(text), &decoded); err == nil {
		if _, isMap := providers.TriggerMap(decoded); isMap {
			return decoded
		}
	}
	return map[string]any{"pageToken": text}
}

func (e *GoogledriveTriggerExecutor) readWatch(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	page, err := e.readChanges(ctx, req, googleDriveReadCheckpoint(req))
	if err != nil {
		return nil, err
	}
	var outputs any
	if len(page.changes) > 0 {
		outputs = map[string]any{"events": page.changes}
	}
	return map[string]any{
		"checkpoint": page.checkpoint,
		"dedupeKey":  page.dedupeKey,
		"hasMore":    page.hasMore,
		"outputs":    outputs,
	}, nil
}

const googleDriveFolderMimeType = "application/vnd.google-apps.folder"
const googleDriveFileListFields = "nextPageToken,incompleteSearch,files(id,name,mimeType,createdTime,modifiedTime,parents,trashed,webViewLink,driveId,size,version,lastModifyingUser(displayName,emailAddress))"

var googleDriveFileChangeTransientReasons = map[string]bool{
	"rateLimitExceeded": true, "userRateLimitExceeded": true,
	"dailyLimitExceeded": true, "sharingRateLimitExceeded": true,
}

var googleDriveFileChangePermanentReasons = map[string]bool{
	"insufficientFilePermissions": true, "appNotAuthorizedToFile": true,
}

type googleDriveFileChangeConfig struct {
	changeType      string
	driveID         string
	folderID        string
	itemTypes       map[string]bool
	maxFilesPerPoll int
	mimeTypes       []string
	namePrefix      string
}

type googleDriveFileChangeCheckpoint struct {
	boundaryKeys []string
	changeType   string
	floor        string
	maxSeen      string
	pageQuery    string
	pageToken    string
	since        string
}

func googleDriveFileChangeResolveConfig(config map[string]any) googleDriveFileChangeConfig {
	changeType, _ := config["changeType"].(string)
	driveID, _ := config["driveId"].(string)
	folderID, _ := config["folderId"].(string)
	namePrefix, _ := config["namePrefix"].(string)
	itemTypes := make(map[string]bool)
	for _, itemType := range triggerPollStringSlice(config["itemTypes"]) {
		itemTypes[itemType] = true
	}
	return googleDriveFileChangeConfig{
		changeType:      changeType,
		driveID:         driveID,
		folderID:        folderID,
		itemTypes:       itemTypes,
		maxFilesPerPoll: triggerPollClampInt(config["maxFilesPerPoll"], 50, 1, 200),
		mimeTypes:       triggerPollStringSlice(config["mimeTypes"]),
		namePrefix:      namePrefix,
	}
}

func googleDriveFileChangeReadCheckpoint(value any) (googleDriveFileChangeCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return googleDriveFileChangeCheckpoint{}, googleDrivePermanent("Google Drive checkpoint is invalid; recreate the Trigger.")
	}
	since, _ := object["since"].(string)
	if _, valid := triggerPollTime(since); !valid {
		return googleDriveFileChangeCheckpoint{}, googleDrivePermanent("Google Drive checkpoint is invalid; recreate the Trigger.")
	}
	checkpoint := googleDriveFileChangeCheckpoint{
		changeType: stringValue(object["changeType"]),
		floor:      stringValue(object["floor"]),
		maxSeen:    stringValue(object["maxSeen"]),
		pageQuery:  stringValue(object["pageQuery"]),
		pageToken:  stringValue(object["pageToken"]),
		since:      since,
	}
	if raw, ok := object["boundaryKeys"].([]any); ok {
		for _, item := range raw {
			if key, ok := item.(string); ok {
				checkpoint.boundaryKeys = append(checkpoint.boundaryKeys, key)
			}
		}
	}
	return checkpoint, nil
}

func googleDriveFileChangeSeeded(now time.Time, change string) map[string]any {
	since := triggerPollISO(now)
	return map[string]any{"changeType": change, "floor": since, "since": since}
}

func googleDriveFileChangeReasons(data any) []string {
	object, _ := providers.TriggerMap(data)
	errorObject, _ := providers.TriggerMap(object["error"])
	reasons := make([]string, 0)
	for _, key := range []string{"errors", "details"} {
		if raw, ok := errorObject[key].([]any); ok {
			for _, item := range raw {
				entry, _ := providers.TriggerMap(item)
				if reason, ok := entry["reason"].(string); ok {
					reasons = append(reasons, reason)
				}
			}
		}
	}
	if status, ok := errorObject["status"].(string); ok {
		reasons = append(reasons, status)
	}
	return reasons
}

func googleDriveFileChangeInsufficientScopes(data any) bool {
	if providers.TriggerContainsString(googleDriveFileChangeReasons(data), "ACCESS_TOKEN_SCOPE_INSUFFICIENT") {
		return true
	}
	object, _ := providers.TriggerMap(data)
	errorObject, _ := providers.TriggerMap(object["error"])
	message, _ := errorObject["message"].(string)
	return strings.Contains(strings.ToLower(message), "insufficient authentication scopes")
}

func googleDriveFileChangeSuccess(data any, status int, operation string) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == http.StatusBadRequest || status == http.StatusNotFound:
		return googleDrivePermanent("Google Drive " + operation + " rejected the configuration.")
	case status == http.StatusUnauthorized:
		return triggerPollConnection("Google Drive " + operation + " rejected the Connection.")
	case status == http.StatusForbidden:
		reasons := googleDriveFileChangeReasons(data)
		for _, reason := range reasons {
			if googleDriveFileChangeTransientReasons[reason] {
				return googleDriveTransient("Google Drive " + operation + " was rate limited.")
			}
		}
		for _, reason := range reasons {
			if googleDriveFileChangePermanentReasons[reason] {
				return googleDrivePermanent("Google Drive " + operation + " was rejected by an ACL.")
			}
		}
		if googleDriveFileChangeInsufficientScopes(data) {
			return triggerPollConnection("Google Drive " + operation + " needs additional scopes.")
		}
	}
	return googleDriveTransient(triggerPollMessage("Google Drive %s failed with status %d.", operation, status))
}

func (e *GoogledriveTriggerExecutor) fileChangeGet(ctx context.Context, req contract.TriggerExecuteRequest, path string, query url.Values) (any, int, error) {
	data, status, err := e.callRaw(ctx, req, http.MethodGet, path, query, nil)
	if err != nil {
		return nil, 0, err
	}
	return data, status, nil
}

func googleDriveFileChangeEscape(value string) string {
	return strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(value)
}

func googleDriveFileChangeWindowStart(since, floor string) int64 {
	started, _ := triggerPollTime(since)
	start := started.UnixMilli() - 60_000
	minimum, ok := triggerPollTime(floor)
	if !ok {
		return start
	}
	return max(start, minimum.UnixMilli())
}

func googleDriveFileChangeTimeField(change string) string {
	if change == "created" {
		return "createdTime"
	}
	return "modifiedTime"
}

func googleDriveFileChangeQuery(config googleDriveFileChangeConfig, since, floor string) string {
	field := googleDriveFileChangeTimeField(config.changeType)
	window := triggerPollISO(time.UnixMilli(googleDriveFileChangeWindowStart(since, floor)).UTC())
	terms := []string{
		"'" + googleDriveFileChangeEscape(config.folderID) + "' in parents",
		"trashed = false",
		field + " >= '" + window + "'",
	}
	if !config.itemTypes["folder"] {
		terms = append(terms, "mimeType != '"+googleDriveFolderMimeType+"'")
	} else if !config.itemTypes["file"] {
		terms = append(terms, "mimeType = '"+googleDriveFolderMimeType+"'")
	}
	if len(config.mimeTypes) > 0 {
		parts := make([]string, 0, len(config.mimeTypes))
		for _, mimeType := range config.mimeTypes {
			parts = append(parts, "mimeType = '"+googleDriveFileChangeEscape(mimeType)+"'")
		}
		terms = append(terms, "("+strings.Join(parts, " or ")+")")
	}
	if config.namePrefix != "" {
		terms = append(terms, "name contains '"+googleDriveFileChangeEscape(config.namePrefix)+"'")
	}
	return strings.Join(terms, " and ")
}

func googleDriveFileChangeCheckpointValue(previous googleDriveFileChangeCheckpoint, change, since string, consumed []string, page map[string]any) map[string]any {
	seen := make(map[string]bool)
	type keyed struct {
		at  int64
		key string
	}
	entries := make([]keyed, 0)
	window := googleDriveFileChangeWindowStart(since, previous.floor)
	for _, key := range append(append([]string(nil), previous.boundaryKeys...), consumed...) {
		if seen[key] {
			continue
		}
		seen[key] = true
		timestamp := key
		if index := strings.Index(key, ":"); index >= 0 {
			timestamp = key[index+1:]
		}
		parsed, ok := triggerPollTime(timestamp)
		if !ok || parsed.UnixMilli() < window {
			continue
		}
		entries = append(entries, keyed{at: parsed.UnixMilli(), key: key})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].at > entries[j].at })
	if len(entries) > 200 {
		entries = entries[:200]
	}
	out := map[string]any{"changeType": change, "since": since}
	if floorTime, ok := triggerPollTime(previous.floor); ok {
		sinceTime, sinceOK := triggerPollTime(since)
		if !sinceOK || sinceTime.UnixMilli()-60_000 < floorTime.UnixMilli() {
			out["floor"] = previous.floor
		}
	}
	for key, value := range page {
		out[key] = value
	}
	if len(entries) > 0 {
		keys := make([]any, 0, len(entries))
		for _, entry := range entries {
			keys = append(keys, entry.key)
		}
		out["boundaryKeys"] = keys
	}
	return out
}

func googleDriveFileChangePageState(pageToken, fingerprint, maxSeen string, hasMaxSeen bool) map[string]any {
	out := map[string]any{"pageQuery": fingerprint, "pageToken": pageToken}
	if hasMaxSeen {
		out["maxSeen"] = maxSeen
	}
	return out
}

func googleDriveFileChangeTrackedTime(file map[string]any, change string) string {
	value, _ := file[googleDriveFileChangeTimeField(change)].(string)
	if value == "" {
		return ""
	}
	if _, ok := triggerPollTime(value); !ok {
		return ""
	}
	return value
}

func googleDriveFileChangeEvent(file map[string]any, id, timestamp, change string) map[string]any {
	itemType := "file"
	if file["mimeType"] == googleDriveFolderMimeType {
		itemType = "folder"
	}
	var user any
	if raw, ok := providers.TriggerMap(file["lastModifyingUser"]); ok {
		user = map[string]any{
			"displayName":  stringValue(raw["displayName"]),
			"emailAddress": stringValue(raw["emailAddress"]),
		}
	}
	parents := []any{}
	if raw, ok := file["parents"].([]any); ok {
		parents = raw
	}
	payload := map[string]any{
		"createdTime":       googleDriveNullableString(file, "createdTime"),
		"driveId":           googleDriveNullableString(file, "driveId"),
		"eventType":         itemType + "_" + change,
		"fileId":            id,
		"itemType":          itemType,
		"lastModifyingUser": user,
		"mimeType":          stringValue(file["mimeType"]),
		"modifiedTime":      googleDriveNullableString(file, "modifiedTime"),
		"name":              stringValue(file["name"]),
		"parents":           parents,
		"webViewLink":       googleDriveNullableString(file, "webViewLink"),
	}
	if size, ok := file["size"].(string); ok {
		payload["size"] = size
	}
	return triggerPollEvent(id+":"+timestamp, payload)
}

func googleDriveNullableString(item map[string]any, key string) any {
	if text, ok := item[key].(string); ok {
		return text
	}
	return nil
}

func googleDriveFileChangeLater(candidate, current string, hasCurrent bool) (string, bool) {
	candidateTime, ok := triggerPollTime(candidate)
	if !ok {
		return current, hasCurrent
	}
	if !hasCurrent {
		return candidate, true
	}
	currentTime, currentOK := triggerPollTime(current)
	if !currentOK || candidateTime.After(currentTime) {
		return candidate, true
	}
	return current, hasCurrent
}

func (e *GoogledriveTriggerExecutor) seedFileChange(ctx context.Context, req contract.TriggerExecuteRequest, config googleDriveFileChangeConfig) (map[string]any, error) {
	query := url.Values{"fields": {"id,name,mimeType,driveId,trashed"}, "supportsAllDrives": {"true"}}
	data, status, err := e.fileChangeGet(ctx, req, "/files/"+url.PathEscape(config.folderID), query)
	if err != nil {
		return nil, err
	}
	if err := googleDriveFileChangeSuccess(data, status, "folder probe"); err != nil {
		return nil, err
	}
	probe, ok := providers.TriggerMap(data)
	if !ok {
		return nil, googleDriveTransient("Google Drive folder probe returned no payload.")
	}
	if probe["mimeType"] != googleDriveFolderMimeType {
		return nil, googleDrivePermanent("Google Drive folderId does not point to a folder.")
	}
	if probe["trashed"] == true {
		return nil, googleDrivePermanent("The Google Drive folder is in the trash.")
	}
	if config.driveID != "" && stringValue(probe["driveId"]) != config.driveID {
		return nil, googleDrivePermanent("The configured Google Drive shared drive does not contain this folder.")
	}
	return googleDriveFileChangeSeeded(providers.TriggerNow(req), config.changeType), nil
}

func (e *GoogledriveTriggerExecutor) readFileChange(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := googleDriveFileChangeResolveConfig(providers.TriggerInputConfig(req))
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.seedFileChange(ctx, req, config)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	checkpoint, err := googleDriveFileChangeReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	if checkpoint.changeType != config.changeType {
		return triggerPollOutputs(googleDriveFileChangeSeeded(providers.TriggerNow(req), config.changeType), nil, 0, false), nil
	}
	queryString := googleDriveFileChangeQuery(config, checkpoint.since, checkpoint.floor)
	fingerprint := config.driveID + "|" + queryString
	pageToken := ""
	if checkpoint.pageQuery == fingerprint {
		pageToken = checkpoint.pageToken
	}
	corpora := "allDrives"
	query := url.Values{
		"corpora":                   {corpora},
		"fields":                    {googleDriveFileListFields},
		"includeItemsFromAllDrives": {"true"},
		"pageSize":                  {strconv.Itoa(min(config.maxFilesPerPoll, maximumPollEventsPerPage))},
		"q":                         {queryString},
		"spaces":                    {"drive"},
		"supportsAllDrives":         {"true"},
	}
	if config.driveID != "" {
		query.Set("corpora", "drive")
		query.Set("driveId", config.driveID)
	}
	if pageToken != "" {
		query.Set("pageToken", pageToken)
	}
	data, status, err := e.fileChangeGet(ctx, req, "/files", query)
	if err != nil {
		return nil, err
	}
	if err := googleDriveFileChangeSuccess(data, status, "files list"); err != nil {
		return nil, err
	}
	page, _ := providers.TriggerMap(data)
	if page == nil {
		page = map[string]any{}
	}
	delivered := make(map[string]bool, len(checkpoint.boundaryKeys))
	for _, key := range checkpoint.boundaryKeys {
		delivered[key] = true
	}
	events := make([]map[string]any, 0)
	consumed := make([]string, 0)
	maxSeen := checkpoint.maxSeen
	hasMaxSeen := pageToken != "" && checkpoint.maxSeen != ""
	for _, item := range asArray(page["files"]) {
		file, ok := providers.TriggerMap(item)
		if !ok {
			continue
		}
		id, _ := file["id"].(string)
		if id == "" {
			continue
		}
		timestamp := googleDriveFileChangeTrackedTime(file, config.changeType)
		if timestamp == "" {
			continue
		}
		event := googleDriveFileChangeEvent(file, id, timestamp, config.changeType)
		key, _ := event["dedupeKey"].(string)
		consumed = append(consumed, key)
		maxSeen, hasMaxSeen = googleDriveFileChangeLater(timestamp, maxSeen, hasMaxSeen)
		if !delivered[key] {
			events = append(events, event)
		}
	}
	if page["incompleteSearch"] == true {
		pageState := map[string]any{}
		if pageToken != "" {
			pageState = googleDriveFileChangePageState(pageToken, fingerprint, maxSeen, hasMaxSeen)
		}
		next := googleDriveFileChangeCheckpointValue(checkpoint, config.changeType, checkpoint.since, consumed, pageState)
		return triggerPollOutputs(next, events, 0, false), nil
	}
	if nextPageToken, _ := page["nextPageToken"].(string); nextPageToken != "" {
		next := googleDriveFileChangeCheckpointValue(checkpoint, config.changeType, checkpoint.since, consumed, googleDriveFileChangePageState(nextPageToken, fingerprint, maxSeen, hasMaxSeen))
		return triggerPollOutputs(next, events, 0, true), nil
	}
	since := checkpoint.since
	if hasMaxSeen {
		// The watermark must never regress: a remaining lookback-window file
		// older than the checkpoint must not reopen the pre-seed window.
		since, _ = googleDriveFileChangeLater(maxSeen, checkpoint.since, true)
	}
	next := googleDriveFileChangeCheckpointValue(checkpoint, config.changeType, since, consumed, map[string]any{})
	return triggerPollOutputs(next, events, 0, false), nil
}
