package comms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"app/services/contract"
	"app/services/providers"
)

var (
	slackUserPattern      = regexp.MustCompile(`^U[A-Z0-9]+$`)
	slackAppPattern       = regexp.MustCompile(`^A[A-Z0-9]+$`)
	slackWorkspacePattern = regexp.MustCompile(`^T[A-Z0-9]+$`)
	slackSignaturePattern = regexp.MustCompile(`^v0=[0-9a-f]{64}$`)
)

var slackEvents = []string{"app_mention", "message.im"}

type slackApplicationSource struct{}

func newSlackApplicationSource() *slackApplicationSource { return &slackApplicationSource{} }

func (s *slackApplicationSource) Kind() string          { return "slack" }
func (s *slackApplicationSource) Provider() string      { return "slackbot" }
func (s *slackApplicationSource) MaximumBodyBytes() int { return 64 * 1024 }
func (s *slackApplicationSource) Managed() bool         { return false }

func (s *slackApplicationSource) Initialize(input map[string]any, accountID string) (contract.TriggerSourceConfiguration, error) {
	if kind, ok := input["kind"].(string); ok && kind != "" && kind != "slack" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Slack bot user identity.")
	}
	if !slackUserPattern.MatchString(accountID) {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Slack bot user identity.")
	}
	eventTypes, err := slackEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	appID, _ := input["appId"].(string)
	workspaceID, _ := input["workspaceId"].(string)
	signingSecret, _ := input["signingSecret"].(string)
	if !slackAppPattern.MatchString(appID) || !slackWorkspacePattern.MatchString(workspaceID) || signingSecret == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid Slack event source configuration.")
	}
	identity, _ := json.Marshal([]any{input["teamId"], input["connectionId"], appID, workspaceID, accountID})
	return contract.TriggerSourceConfiguration{
		Identity:   string(identity),
		EventTypes: eventTypes,
		Config:     map[string]any{"appId": appID, "workspaceId": workspaceID, "accountId": accountID},
		Secrets:    map[string]any{"signingSecret": signingSecret},
		State:      map[string]any{},
	}, nil
}

func (s *slackApplicationSource) Update(source contract.TriggerSourceConfiguration, input map[string]any) (contract.TriggerSourceConfiguration, error) {
	eventTypes, err := slackEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	signingSecret := providers.TriggerSourceSecretString(source, "signingSecret")
	if value, ok := input["signingSecret"].(string); ok && value != "" {
		signingSecret = value
	}
	state := source.State
	if signingSecret != providers.TriggerSourceSecretString(source, "signingSecret") {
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

func (s *slackApplicationSource) View(source contract.TriggerSourceConfiguration, _ time.Time) map[string]any {
	return map[string]any{
		"appId":                       providers.TriggerConfigString(source.Config, "appId"),
		"workspaceId":                 providers.TriggerConfigString(source.Config, "workspaceId"),
		"manageSubscriptions":         false,
		"verificationTokenConfigured": false,
		"encryptKeyConfigured":        false,
		"signingSecretConfigured":     true,
		"verifiedAt":                  providers.TriggerSourceVerifiedAt(source.State),
	}
}

func (s *slackApplicationSource) Ready(source contract.TriggerSourceConfiguration, _ time.Time) bool {
	_, ok := source.State["verifiedAt"]
	return ok && providers.TriggerSourceNumber(source.State["verifiedAt"])
}

func (s *slackApplicationSource) Receive(_ context.Context, source contract.TriggerSourceConfiguration, body []byte, headers map[string]string, now time.Time, _ contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	timestamp := headers["x-slack-request-timestamp"]
	signature := headers["x-slack-signature"]
	if !validTenDigitTimestamp(timestamp) || absMillis(now.UnixMilli()-timestampMillis(timestamp)) > 300_000 {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Slack signature or timestamp.")
	}
	if !slackSignaturePattern.MatchString(signature) || !verifySlackHMAC(body, timestamp, signature, providers.TriggerSourceSecretString(source, "signingSecret")) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Slack signature or timestamp.")
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Slack envelope.")
	}
	if payload["type"] == "url_verification" {
		challenge, _ := payload["challenge"].(string)
		if challenge == "" || len(challenge) > 1024 {
			return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Slack challenge.")
		}
		state := providers.TriggerCloneMap(source.State)
		state["verifiedAt"] = now.UnixMilli()
		encoded, _ := json.Marshal(map[string]any{"challenge": challenge})
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 200, Body: string(encoded), Headers: map[string]string{"content-type": "application/json"}},
			State:    state,
		}, nil
	}
	ignored := func() (contract.TriggerSourceReceiveResult, error) {
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 200, Body: "{}", Headers: map[string]string{"content-type": "application/json"}},
			State:    source.State,
		}, nil
	}
	appID := providers.TriggerConfigString(source.Config, "appId")
	workspaceID := providers.TriggerConfigString(source.Config, "workspaceId")
	accountID := providers.TriggerConfigString(source.Config, "accountId")
	if payload["type"] != "event_callback" || payload["api_app_id"] != appID || payload["team_id"] != workspaceID {
		return ignored()
	}
	authorized := false
	if authorizations, ok := payload["authorizations"].([]any); ok {
		for _, item := range authorizations {
			authorization, ok := item.(map[string]any)
			if !ok || authorization["is_bot"] != true {
				continue
			}
			if authorization["user_id"] == accountID && authorization["team_id"] == workspaceID {
				authorized = true
				break
			}
		}
	}
	if !authorized {
		return ignored()
	}
	event, ok := payload["event"].(map[string]any)
	if !ok || event["bot_id"] != nil || event["subtype"] != nil || event["user"] == accountID || payload["is_ext_shared_channel"] == true {
		return ignored()
	}
	eventType := ""
	if event["type"] == "app_mention" {
		eventType = "app_mention"
	} else if event["type"] == "message" && event["channel_type"] == "im" {
		eventType = "message.im"
	}
	if eventType == "" {
		return ignored()
	}
	eventID, _ := payload["event_id"].(string)
	channel, channelOK := event["channel"].(string)
	user, userOK := event["user"].(string)
	text, textOK := event["text"].(string)
	ts, tsOK := event["ts"].(string)
	if eventID == "" || !channelOK || !userOK || !textOK || !tsOK {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Incomplete Slack event.")
	}
	var threadTS any
	if value, ok := event["thread_ts"].(string); ok {
		threadTS = value
	}
	return contract.TriggerSourceReceiveResult{
		Event: &contract.TriggerSourceEvent{
			ID:   eventID,
			Type: eventType,
			Payload: map[string]any{
				"event":      eventType,
				"deliveryId": eventID,
				"appId":      appID,
				"teamId":     workspaceID,
				"channel":    channel,
				"user":       user,
				"text":       text,
				"ts":         ts,
				"threadTs":   threadTS,
				"body":       event,
			},
		},
	}, nil
}

func (s *slackApplicationSource) DecodeReceive(payload map[string]any) (string, map[string]any, error) {
	return providers.DecodeSharedSourceReceive(payload, "Invalid shared slack event.")
}

func (s *slackApplicationSource) Matches(config map[string]any, event contract.TriggerSourceEvent) bool {
	if !providers.TriggerContainsString(sourceStringList(config["eventTypes"]), event.Type) {
		return false
	}
	channels := sourceStringList(config["channelIds"])
	if len(channels) == 0 {
		return true
	}
	channel, _ := event.Payload["channel"].(string)
	return providers.TriggerContainsString(channels, channel)
}

func (s *slackApplicationSource) Resources(contract.TriggerSourceConfiguration, map[string]any, string) ([]contract.TriggerResourceSubscription, error) {
	return []contract.TriggerResourceSubscription{}, nil
}

func slackEventTypes(input map[string]any) ([]string, error) {
	values, err := sourceEventTypes(input)
	if err != nil {
		return nil, err
	}
	for _, value := range values {
		if !providers.TriggerContainsString(slackEvents, value) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported Slack event type.")
		}
	}
	return values, nil
}

func verifySlackHMAC(body []byte, timestamp, signature, secret string) bool {
	if secret == "" {
		return false
	}
	signed := fmt.Sprintf("v0:%s:%s", timestamp, string(body))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signed))
	expected := hex.EncodeToString(mac.Sum(nil))
	return providers.TriggerSameSecret(signature[3:], expected)
}

// SlackBotTriggerExecutor handles slackbot.on_event operations.
type SlackBotTriggerExecutor struct {
	trigger *providers.TriggerExecutor
}

func NewSlackBotTriggerExecutor() *SlackBotTriggerExecutor {
	source := newSlackApplicationSource()
	return &SlackBotTriggerExecutor{trigger: &providers.TriggerExecutor{
		Service:   "slackbot",
		TriggerID: "slackbot.on_event",
		Source:    source,
	}}
}

func (e *SlackBotTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}
