package comms

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

var (
	intercomAccountPattern   = regexp.MustCompile(`^[^:]+:[^:]+$`)
	intercomSignaturePattern = regexp.MustCompile(`^sha1=[0-9a-f]{40}$`)
	intercomEvents           = []string{"conversation.user.created", "conversation.user.replied", "ticket.created"}
)

type intercomApplicationSource struct{}

func newIntercomApplicationSource() *intercomApplicationSource { return &intercomApplicationSource{} }

func (s *intercomApplicationSource) Kind() string          { return "intercom" }
func (s *intercomApplicationSource) Provider() string      { return "intercom" }
func (s *intercomApplicationSource) MaximumBodyBytes() int { return 64 * 1024 }
func (s *intercomApplicationSource) Managed() bool         { return false }

func (s *intercomApplicationSource) Initialize(input map[string]any, accountID string) (contract.TriggerSourceConfiguration, error) {
	if kind, ok := input["kind"].(string); ok && kind != "" && kind != "intercom" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Intercom workspace and administrator identity.")
	}
	if !intercomAccountPattern.MatchString(accountID) {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Intercom workspace and administrator identity.")
	}
	eventTypes, err := intercomEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	appID, _ := input["appId"].(string)
	signingSecret, _ := input["signingSecret"].(string)
	if appID == "" || signingSecret == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid Intercom event source configuration.")
	}
	workspaceID := strings.SplitN(accountID, ":", 2)[0]
	identity, _ := json.Marshal([]any{input["teamId"], input["connectionId"], appID, accountID})
	return contract.TriggerSourceConfiguration{
		Identity:   string(identity),
		EventTypes: eventTypes,
		Config:     map[string]any{"appId": appID, "workspaceId": workspaceID, "accountId": accountID},
		Secrets:    map[string]any{"signingSecret": signingSecret},
		State:      map[string]any{},
	}, nil
}

func (s *intercomApplicationSource) Update(source contract.TriggerSourceConfiguration, input map[string]any) (contract.TriggerSourceConfiguration, error) {
	if value, ok := input["verificationToken"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Intercom uses the application Client Secret.")
	}
	if value, ok := input["encryptKey"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Intercom uses the application Client Secret.")
	}
	eventTypes, err := intercomEventTypes(input)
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

func (s *intercomApplicationSource) View(source contract.TriggerSourceConfiguration, _ time.Time) map[string]any {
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

func (s *intercomApplicationSource) Ready(source contract.TriggerSourceConfiguration, _ time.Time) bool {
	_, ok := source.State["verifiedAt"]
	return ok && providers.TriggerSourceNumber(source.State["verifiedAt"])
}

func (s *intercomApplicationSource) Receive(_ context.Context, source contract.TriggerSourceConfiguration, body []byte, headers map[string]string, now time.Time, _ contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	signature := headers["x-hub-signature"]
	if !intercomSignaturePattern.MatchString(signature) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Intercom signature.")
	}
	if !providers.TriggerVerifyHMAC(body, signature[5:], providers.TriggerSourceSecretString(source, "signingSecret"), true) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Intercom signature.")
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil || payload["type"] != "notification_event" {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Intercom notification.")
	}
	empty := func(state map[string]any) (contract.TriggerSourceReceiveResult, error) {
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 200, Body: "{}", Headers: map[string]string{"content-type": "application/json"}},
			State:    state,
		}, nil
	}
	if payload["app_id"] != source.Config["workspaceId"] {
		return empty(source.State)
	}
	if payload["topic"] == "ping" {
		state := providers.TriggerCloneMap(source.State)
		state["verifiedAt"] = now.UnixMilli()
		return empty(state)
	}
	topic, _ := payload["topic"].(string)
	// conversation.user.* topics only carry customer messages; admin replies
	// are delivered under conversation.admin.* topics and are not subscribed.
	if !providers.TriggerContainsString(intercomEvents, topic) {
		return empty(source.State)
	}
	id, _ := payload["id"].(string)
	data, dataOK := payload["data"].(map[string]any)
	item, itemOK := data["item"].(map[string]any)
	objectID, objectOK := item["id"].(string)
	if id == "" || !dataOK || !itemOK || !objectOK {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Incomplete Intercom notification.")
	}
	return contract.TriggerSourceReceiveResult{
		Event: &contract.TriggerSourceEvent{
			ID:   id,
			Type: topic,
			Payload: map[string]any{
				"event":       topic,
				"deliveryId":  id,
				"workspaceId": payload["app_id"],
				"objectId":    objectID,
				"body":        item,
			},
		},
	}, nil
}

func (s *intercomApplicationSource) DecodeReceive(payload map[string]any) (string, map[string]any, error) {
	return providers.DecodeSharedSourceReceive(payload, "Invalid shared intercom event.")
}

func (s *intercomApplicationSource) Matches(config map[string]any, event contract.TriggerSourceEvent) bool {
	return providers.TriggerContainsString(sourceStringList(config["eventTypes"]), event.Type)
}

func (s *intercomApplicationSource) Resources(contract.TriggerSourceConfiguration, map[string]any, string) ([]contract.TriggerResourceSubscription, error) {
	return []contract.TriggerResourceSubscription{}, nil
}

func intercomEventTypes(input map[string]any) ([]string, error) {
	values, err := sourceEventTypes(input)
	if err != nil {
		return nil, err
	}
	for _, value := range values {
		if !providers.TriggerContainsString(intercomEvents, value) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported Intercom event type.")
		}
	}
	return values, nil
}

// IntercomTriggerExecutor handles intercom.on_conversation_event operations.
type IntercomTriggerExecutor struct {
	trigger *providers.TriggerExecutor
}

func NewIntercomTriggerExecutor() *IntercomTriggerExecutor {
	source := newIntercomApplicationSource()
	return &IntercomTriggerExecutor{trigger: &providers.TriggerExecutor{
		Service:   "intercom",
		TriggerID: "intercom.on_conversation_event",
		Source:    source,
	}}
}

func (e *IntercomTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}
