package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

var firefliesSourceEvents = []string{"meeting.transcribed", "meeting.summarized"}

type firefliesAccountSource struct{}

func newFirefliesAccountSource() *firefliesAccountSource { return &firefliesAccountSource{} }

func (s *firefliesAccountSource) Kind() string          { return "fireflies" }
func (s *firefliesAccountSource) Provider() string      { return "fireflies" }
func (s *firefliesAccountSource) MaximumBodyBytes() int { return 64 * 1024 }
func (s *firefliesAccountSource) Managed() bool         { return false }

func (s *firefliesAccountSource) Initialize(input map[string]any, accountID string) (contract.TriggerSourceConfiguration, error) {
	if kind, ok := input["kind"].(string); ok && kind != "" && kind != "fireflies" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Fireflies account identity.")
	}
	if accountID == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Fireflies account identity.")
	}
	eventTypes, err := firefliesEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	signingSecret, _ := input["signingSecret"].(string)
	if signingSecret == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid Fireflies event source configuration.")
	}
	identity, _ := json.Marshal([]any{input["teamId"], input["connectionId"], accountID})
	return contract.TriggerSourceConfiguration{
		Identity:   string(identity),
		EventTypes: eventTypes,
		Config:     map[string]any{"appId": accountID, "accountId": accountID},
		Secrets:    map[string]any{"signingSecret": signingSecret},
		State:      map[string]any{},
	}, nil
}

func (s *firefliesAccountSource) Update(source contract.TriggerSourceConfiguration, input map[string]any) (contract.TriggerSourceConfiguration, error) {
	if value, ok := input["verificationToken"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Fireflies uses the Webhooks V2 Signing Secret.")
	}
	if value, ok := input["encryptKey"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Fireflies uses the Webhooks V2 Signing Secret.")
	}
	eventTypes, err := firefliesEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	signingSecret, _ := source.Secrets["signingSecret"].(string)
	if value, ok := input["signingSecret"].(string); ok && value != "" {
		signingSecret = value
	}
	state := source.State
	if previous, _ := source.Secrets["signingSecret"].(string); signingSecret != previous {
		state = map[string]any{}
	}
	return contract.TriggerSourceConfiguration{
		Identity:   source.Identity,
		EventTypes: eventTypes,
		Config:     source.Config,
		Secrets:    map[string]any{"signingSecret": signingSecret},
		State:      state,
	}, nil
}

func (s *firefliesAccountSource) View(source contract.TriggerSourceConfiguration, _ time.Time) map[string]any {
	appID, _ := source.Config["appId"].(string)
	return map[string]any{
		"appId":                       appID,
		"manageSubscriptions":         false,
		"verificationTokenConfigured": false,
		"encryptKeyConfigured":        false,
		"signingSecretConfigured":     true,
		"verifiedAt":                  firefliesVerifiedAt(source.State),
	}
}

func (s *firefliesAccountSource) Ready(source contract.TriggerSourceConfiguration, _ time.Time) bool {
	value, ok := source.State["verifiedAt"]
	if !ok {
		return false
	}
	_, ok = providers.TriggerInt64(value)
	return ok
}

func (s *firefliesAccountSource) Receive(ctx context.Context, source contract.TriggerSourceConfiguration, body []byte, headers map[string]string, now time.Time, hooks contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	signature := headers["x-hub-signature"]
	if !strings.HasPrefix(signature, "sha256=") || !providers.TriggerVerifyHMAC(body, signature[7:], sourceSecretString(source, "signingSecret"), false) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Fireflies signature.")
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Fireflies envelope.")
	}
	event, _ := payload["event"].(string)
	if event == "" {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Fireflies envelope.")
	}
	empty := func() (contract.TriggerSourceReceiveResult, error) {
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 200, Body: "{}", Headers: map[string]string{"content-type": "application/json"}},
			State:    source.State,
		}, nil
	}
	if !containsString(firefliesSourceEvents, event) {
		return empty()
	}
	meetingID, _ := payload["meeting_id"].(string)
	timestamp, timestampOK := providers.TriggerInt64(payload["timestamp"])
	if meetingID == "" || len(meetingID) > 256 || !timestampOK || timestamp < 0 {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Incomplete Fireflies event.")
	}
	var processedAt int64
	if value, ok := payload["reprocessed_at"]; ok && value != nil {
		parsed, ok := providers.TriggerInt64(value)
		if !ok || parsed <= 0 {
			return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Incomplete Fireflies event.")
		}
		processedAt = parsed
	}
	if hooks.Identity == nil {
		return contract.TriggerSourceReceiveResult{}, contract.Errorf(contract.ErrInvalidInput, "Fireflies meeting verification is unavailable.")
	}
	identity, err := hooks.Identity(ctx, map[string]any{"meetingId": meetingID})
	if err != nil {
		return contract.TriggerSourceReceiveResult{}, err
	}
	accountID, _ := source.Config["accountId"].(string)
	accessible, accessibleOK := identity["accessible"].(bool)
	if identity == nil || identity["accountId"] != accountID || identity["meetingId"] != meetingID || !accessibleOK {
		return contract.TriggerSourceReceiveResult{}, contract.Errorf(contract.ErrInvalidInput, "Fireflies returned an invalid meeting access result.")
	}
	if !accessible {
		return empty()
	}
	version := processedAt
	stream, _ := json.Marshal([]any{event, meetingID})
	deliveryID, _ := json.Marshal([]any{event, meetingID, version})
	var reprocessed any
	if value, ok := payload["reprocessed_at"]; ok {
		reprocessed = value
	}
	var clientReference any
	if value, ok := payload["client_reference_id"].(string); ok {
		clientReference = value
	}
	state := providers.TriggerCloneMap(source.State)
	state["verifiedAt"] = now.UnixMilli()
	return contract.TriggerSourceReceiveResult{
		State: state,
		Event: &contract.TriggerSourceEvent{
			ID:       string(deliveryID),
			Type:     event,
			Ordering: &contract.TriggerEventOrdering{Key: string(stream), Version: version},
			Payload: map[string]any{
				"event":      event,
				"deliveryId": string(deliveryID),
				"accountId":  accountID,
				"meetingId":  meetingID,
				"body": map[string]any{
					"event":               event,
					"meeting_id":          meetingID,
					"reprocessed_at":      reprocessed,
					"client_reference_id": clientReference,
				},
			},
		},
	}, nil
}

func (s *firefliesAccountSource) Matches(config map[string]any, event contract.TriggerSourceEvent) bool {
	list, ok := providers.TriggerStringList(config["eventTypes"])
	return ok && containsString(list, event.Type)
}

func (s *firefliesAccountSource) Resources(contract.TriggerSourceConfiguration, map[string]any, string) ([]contract.TriggerResourceSubscription, error) {
	return []contract.TriggerResourceSubscription{}, nil
}

func firefliesEventTypes(input map[string]any) ([]string, error) {
	values, ok := providers.TriggerStringList(input["eventTypes"])
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
	}
	for _, value := range values {
		if !containsString(firefliesSourceEvents, value) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported Fireflies event.")
		}
	}
	return values, nil
}

// FirefliesTriggerExecutor handles fireflies.on_meeting_ready operations.
type FirefliesTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewFirefliesTriggerExecutor() *FirefliesTriggerExecutor {
	source := newFirefliesAccountSource()
	executor := &FirefliesTriggerExecutor{client: http.DefaultClient, baseURL: firefliesBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "fireflies",
		TriggerID: "fireflies.on_meeting_ready",
		Source:    source,
		HooksFor: func(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceHooks {
			return contract.TriggerSourceHooks{Identity: executor.sourceIdentity(ctx, req)}
		},
	}
	return executor
}

func (e *FirefliesTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func (e *FirefliesTriggerExecutor) sourceIdentity(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceIdentityFunc {
	return func(_ context.Context, config map[string]any) (map[string]any, error) {
		accountID := providers.TriggerAccountID(req)
		if accountID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Fireflies requires a verified connection identity.")
		}
		meetingID, hasMeeting := config["meetingId"]
		if !hasMeeting || meetingID == nil {
			return map[string]any{"accountId": accountID}, nil
		}
		meeting, ok := meetingID.(string)
		if !ok || meeting == "" || len(meeting) > 256 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Fireflies meeting ID.")
		}
		auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fireflies", providers.APIKeyHeader("Authorization", "Bearer "))
		if err != nil {
			return nil, err
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost,
			URL:    e.baseURL + "/graphql",
			Headers: map[string]string{
				auth.HeaderName: auth.HeaderValue,
				"accept":        "application/json",
				"content-type":  "application/json",
				"user-agent":    providers.ProviderUserAgent,
			},
			Body: map[string]any{
				"query":     "query TriggerMeeting($id: String!) { transcript(id: $id) { id } }",
				"variables": map[string]any{"id": meeting},
			},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, "Fireflies request failed."), secret)
		}
		var response map[string]any
		if err := json.Unmarshal(raw, &response); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Fireflies access response.")
		}
		if errors, ok := response["errors"].([]any); ok && len(errors) > 0 {
			denied := true
			for _, item := range errors {
				entry, _ := item.(map[string]any)
				extensions, _ := entry["extensions"].(map[string]any)
				code := ""
				if extensions != nil {
					code, _ = extensions["code"].(string)
				}
				if code == "" {
					code, _ = entry["code"].(string)
				}
				if code != "object_not_found" && code != "forbidden" && code != "not_in_team" {
					denied = false
				}
			}
			if denied {
				return map[string]any{"accountId": accountID, "meetingId": meeting, "accessible": false}, nil
			}
			return nil, &contract.RuntimeError{Code: "provider_error", Status: 502, Message: "Fireflies could not verify meeting access."}
		}
		data, ok := response["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Fireflies access response.")
		}
		transcript, hasTranscript := data["transcript"]
		if !hasTranscript || transcript == nil {
			return map[string]any{"accountId": accountID, "meetingId": meeting, "accessible": false}, nil
		}
		record, ok := transcript.(map[string]any)
		if !ok || record["id"] != meeting {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: 502, Message: "Fireflies returned a different meeting."}
		}
		return map[string]any{"accountId": accountID, "meetingId": meeting, "accessible": true}, nil
	}
}

func sourceSecretString(source contract.TriggerSourceConfiguration, key string) string {
	value, _ := source.Secrets[key].(string)
	return value
}

func firefliesVerifiedAt(state map[string]any) any {
	value, ok := state["verifiedAt"]
	if !ok {
		return nil
	}
	millis, ok := providers.TriggerInt64(value)
	if !ok {
		return nil
	}
	return time.UnixMilli(millis).UTC().Format("2006-01-02T15:04:05.000Z")
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
