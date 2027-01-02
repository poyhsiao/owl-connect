package comms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"app/services/contract"
	"app/services/providers"
)

type zoomApplicationSource struct{}

func newZoomApplicationSource() *zoomApplicationSource { return &zoomApplicationSource{} }

func (s *zoomApplicationSource) Kind() string          { return "zoom" }
func (s *zoomApplicationSource) Provider() string      { return "zoom" }
func (s *zoomApplicationSource) MaximumBodyBytes() int { return 64 * 1024 }
func (s *zoomApplicationSource) Managed() bool         { return false }

func (s *zoomApplicationSource) Initialize(input map[string]any, accountID string) (contract.TriggerSourceConfiguration, error) {
	if kind, ok := input["kind"].(string); ok && kind != "" && kind != "zoom" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Zoom connection identity.")
	}
	if accountID == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Zoom connection identity.")
	}
	eventTypes, err := zoomEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	appID, _ := input["appId"].(string)
	signingSecret, _ := input["signingSecret"].(string)
	if appID == "" || signingSecret == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid Zoom event source configuration.")
	}
	identity, _ := json.Marshal([]any{input["teamId"], input["connectionId"], appID, accountID})
	return contract.TriggerSourceConfiguration{
		Identity:   string(identity),
		EventTypes: eventTypes,
		Config:     map[string]any{"appId": appID, "accountId": accountID},
		Secrets:    map[string]any{"signingSecret": signingSecret},
		State:      map[string]any{},
	}, nil
}

func (s *zoomApplicationSource) VerifyIdentity(ctx context.Context, source contract.TriggerSourceConfiguration, read contract.TriggerSourceIdentityFunc) (contract.TriggerSourceConfiguration, error) {
	if read == nil {
		return source, nil
	}
	identity, err := read(ctx, source.Config)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	// accountId binds the OAuth connection identity; /users/me's account_id is
	// stored as zoomAccountId and matched against recorded webhook payloads.
	if identity == nil || identity["accountId"] != source.Config["accountId"] {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Zoom did not return the connected user and account identity.")
	}
	userID, _ := identity["userId"].(string)
	zoomAccountID, _ := identity["zoomAccountId"].(string)
	if userID == "" || zoomAccountID == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Zoom did not return the connected user and account identity.")
	}
	if existing, ok := source.Config["userId"].(string); ok && existing != "" {
		if existing != userID || source.Config["zoomAccountId"] != zoomAccountID {
			return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "The Zoom user or account changed. Recreate the event source.")
		}
	}
	config := providers.TriggerCloneMap(source.Config)
	config["userId"] = userID
	config["zoomAccountId"] = zoomAccountID
	source.Config = config
	return source, nil
}

func (s *zoomApplicationSource) Update(source contract.TriggerSourceConfiguration, input map[string]any) (contract.TriggerSourceConfiguration, error) {
	if value, ok := input["verificationToken"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Zoom uses the Webhook Secret Token.")
	}
	if value, ok := input["encryptKey"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Zoom uses the Webhook Secret Token.")
	}
	eventTypes, err := zoomEventTypes(input)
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

func (s *zoomApplicationSource) View(source contract.TriggerSourceConfiguration, _ time.Time) map[string]any {
	return map[string]any{
		"appId":                       providers.TriggerConfigString(source.Config, "appId"),
		"manageSubscriptions":         false,
		"verificationTokenConfigured": false,
		"encryptKeyConfigured":        false,
		"signingSecretConfigured":     true,
		"verifiedAt":                  providers.TriggerSourceVerifiedAt(source.State),
	}
}

func (s *zoomApplicationSource) Ready(source contract.TriggerSourceConfiguration, _ time.Time) bool {
	_, ok := source.State["verifiedAt"]
	return ok && providers.TriggerSourceNumber(source.State["verifiedAt"])
}

func (s *zoomApplicationSource) Receive(_ context.Context, source contract.TriggerSourceConfiguration, body []byte, headers map[string]string, now time.Time, _ contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	timestamp := headers["x-zm-request-timestamp"]
	signature := headers["x-zm-signature"]
	if !validTenDigitTimestamp(timestamp) || absMillis(now.UnixMilli()-timestampMillis(timestamp)) > 300_000 || len(signature) < 3 || signature[:3] != "v0=" {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Zoom signature or timestamp.")
	}
	if !verifySlackHMAC(body, timestamp, signature, providers.TriggerSourceSecretString(source, "signingSecret")) || len(signature) != 3+64 {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Zoom signature.")
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Zoom envelope.")
	}
	inner, ok := payload["payload"].(map[string]any)
	if !ok || inner == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Zoom envelope.")
	}
	if payload["event"] == "endpoint.url_validation" {
		plainToken, _ := inner["plainToken"].(string)
		if plainToken == "" || len(plainToken) > 1024 {
			return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Zoom challenge.")
		}
		mac := hmac.New(sha256.New, []byte(providers.TriggerSourceSecretString(source, "signingSecret")))
		mac.Write([]byte(plainToken))
		encoded, _ := json.Marshal(map[string]any{"plainToken": plainToken, "encryptedToken": hex.EncodeToString(mac.Sum(nil))})
		state := providers.TriggerCloneMap(source.State)
		state["verifiedAt"] = now.UnixMilli()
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
	object, ok := inner["object"].(map[string]any)
	if payload["event"] != "recording.completed" || inner["account_id"] != source.Config["zoomAccountId"] ||
		!ok || object["host_id"] != source.Config["userId"] {
		return ignored()
	}
	uuid, _ := object["uuid"].(string)
	filesRaw, filesOK := object["recording_files"].([]any)
	if uuid == "" || !filesOK {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Incomplete Zoom recording.")
	}
	files := make([]any, 0, len(filesRaw))
	for _, item := range filesRaw {
		file, ok := item.(map[string]any)
		if ok && file["status"] == "completed" {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return ignored()
	}
	recording := providers.TriggerCloneMap(object)
	recording["recording_files"] = files
	return contract.TriggerSourceReceiveResult{
		Event: &contract.TriggerSourceEvent{
			ID:   uuid,
			Type: "recording.completed",
			Payload: map[string]any{
				"event":       "recording.completed",
				"deliveryId":  uuid,
				"accountId":   inner["account_id"],
				"meetingUuid": uuid,
				"body":        recording,
			},
		},
	}, nil
}

func (s *zoomApplicationSource) DecodeReceive(payload map[string]any) (string, map[string]any, error) {
	return providers.DecodeSharedSourceReceive(payload, "Invalid shared zoom event.")
}

func (s *zoomApplicationSource) Matches(config map[string]any, event contract.TriggerSourceEvent) bool {
	return providers.TriggerContainsString(sourceStringList(config["eventTypes"]), event.Type)
}

func (s *zoomApplicationSource) Resources(contract.TriggerSourceConfiguration, map[string]any, string) ([]contract.TriggerResourceSubscription, error) {
	return []contract.TriggerResourceSubscription{}, nil
}

func zoomEventTypes(input map[string]any) ([]string, error) {
	values, err := sourceEventTypes(input)
	if err != nil {
		return nil, err
	}
	if len(values) != 1 || values[0] != "recording.completed" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Only completed Zoom cloud recordings are supported.")
	}
	return values, nil
}

// ZoomTriggerExecutor handles zoom.on_recording_ready operations.
type ZoomTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewZoomTriggerExecutor() *ZoomTriggerExecutor {
	source := newZoomApplicationSource()
	executor := &ZoomTriggerExecutor{client: http.DefaultClient, baseURL: zoomAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "zoom",
		TriggerID: "zoom.on_recording_ready",
		Source:    source,
		HooksFor: func(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceHooks {
			return contract.TriggerSourceHooks{Identity: executor.sourceIdentity(ctx, req)}
		},
	}
	return executor
}

func (e *ZoomTriggerExecutor) sourceIdentity(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceIdentityFunc {
	return func(_ context.Context, _ map[string]any) (map[string]any, error) {
		token, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Zoom")
		if err != nil {
			return nil, err
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     e.baseURL + "/users/me",
			Headers: map[string]string{"authorization": tokenType + " " + token, "accept": "application/json", "user-agent": providers.ProviderUserAgent},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, token)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderError("Zoom", token, status, raw)
		}
		var user map[string]any
		if err := json.Unmarshal(raw, &user); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Zoom did not return a verified user and account identity.")
		}
		userID, _ := user["id"].(string)
		accountID, _ := user["account_id"].(string)
		if userID == "" || accountID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Zoom did not return a verified user and account identity.")
		}
		return map[string]any{
			"accountId":     providers.TriggerAccountID(req),
			"userId":        userID,
			"zoomAccountId": accountID,
		}, nil
	}
}

func (e *ZoomTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}
