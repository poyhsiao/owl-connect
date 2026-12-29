package comms

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const feishuSourceMaximumBodyBytes = 64 * 1024

var (
	feishuAccountPattern = regexp.MustCompile(`^cli_[a-zA-Z0-9]+$`)
	feishuEventPattern   = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,127}$`)
	feishuBase64Pattern  = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)
)

type feishuAppBotSource struct{}

func newFeishuAppBotSource() *feishuAppBotSource { return &feishuAppBotSource{} }

func (s *feishuAppBotSource) Kind() string          { return "feishu" }
func (s *feishuAppBotSource) Provider() string      { return "feishu_app_bot" }
func (s *feishuAppBotSource) MaximumBodyBytes() int { return feishuSourceMaximumBodyBytes }
func (s *feishuAppBotSource) Managed() bool         { return false }

func (s *feishuAppBotSource) Initialize(input map[string]any, accountID string) (contract.TriggerSourceConfiguration, error) {
	if kind, ok := input["kind"]; ok && kind != nil {
		text, ok := kind.(string)
		if !ok || text != "feishu" {
			return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Expected a Feishu source.")
		}
	}
	if !feishuAccountPattern.MatchString(accountID) {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified application identity.")
	}
	eventTypes, err := sourceEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	verificationToken, _ := input["verificationToken"].(string)
	encryptKey, _ := input["encryptKey"].(string)
	if verificationToken == "" || encryptKey == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Feishu requires a verification token and encrypt key.")
	}
	manageSubscriptions, _ := input["manageSubscriptions"].(bool)
	return contract.TriggerSourceConfiguration{
		Identity:   accountID,
		EventTypes: eventTypes,
		Config:     map[string]any{"manageSubscriptions": manageSubscriptions},
		Secrets:    map[string]any{"verificationToken": verificationToken, "encryptKey": encryptKey},
		State:      map[string]any{},
	}, nil
}

func (s *feishuAppBotSource) Update(source contract.TriggerSourceConfiguration, input map[string]any) (contract.TriggerSourceConfiguration, error) {
	eventTypes, err := sourceEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	verificationToken := sourceSecretsString(source, "verificationToken")
	if value, ok := input["verificationToken"].(string); ok {
		verificationToken = value
	}
	encryptKey := sourceSecretsString(source, "encryptKey")
	if value, ok := input["encryptKey"].(string); ok {
		encryptKey = value
	}
	changed := verificationToken != sourceSecretsString(source, "verificationToken") || encryptKey != sourceSecretsString(source, "encryptKey")
	state := source.State
	if changed {
		state = map[string]any{}
	}
	return contract.TriggerSourceConfiguration{
		Identity:   source.Identity,
		EventTypes: eventTypes,
		Config:     source.Config,
		Secrets:    map[string]any{"verificationToken": verificationToken, "encryptKey": encryptKey},
		State:      state,
	}, nil
}

func (s *feishuAppBotSource) View(source contract.TriggerSourceConfiguration, _ time.Time) map[string]any {
	manage, _ := source.Config["manageSubscriptions"].(bool)
	return map[string]any{
		"appId":                       source.Identity,
		"manageSubscriptions":         manage,
		"verificationTokenConfigured": true,
		"encryptKeyConfigured":        true,
		"verifiedAt":                  sourceVerifiedAt(source.State),
	}
}

func (s *feishuAppBotSource) Ready(source contract.TriggerSourceConfiguration, _ time.Time) bool {
	_, ok := source.State["verifiedAt"]
	return ok && sourceNumber(source.State["verifiedAt"])
}

func (s *feishuAppBotSource) Receive(_ context.Context, source contract.TriggerSourceConfiguration, body []byte, headers map[string]string, now time.Time, _ contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil || envelope == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Feishu envelope.")
	}
	encrypted, ok := envelope["encrypt"].(string)
	if !ok || encrypted == "" || !feishuBase64Pattern.MatchString(encrypted) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("An encrypted Feishu envelope is required.")
	}
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(encrypted)
	}
	if err != nil || len(raw) < 32 || len(raw)%16 != 0 {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid encrypted Feishu envelope.")
	}
	plain, err := decryptFeishu(raw, sourceSecretsString(source, "encryptKey"))
	if err != nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid encrypted Feishu envelope.")
	}
	var value map[string]any
	if err := json.Unmarshal(plain, &value); err != nil || value == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Feishu event.")
	}
	header, _ := value["header"].(map[string]any)
	tokenValue := value["token"]
	if header != nil {
		if token, ok := header["token"]; ok {
			tokenValue = token
		}
	}
	token, _ := tokenValue.(string)
	if !providers.TriggerSameSecret(token, sourceSecretsString(source, "verificationToken")) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Feishu verification token.")
	}
	if value["type"] == "url_verification" {
		challenge, _ := value["challenge"].(string)
		if challenge == "" || len(challenge) > 1024 {
			return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid challenge.")
		}
		state := providers.TriggerCloneMap(source.State)
		state["verifiedAt"] = now.UnixMilli()
		response, _ := json.Marshal(map[string]any{"challenge": challenge})
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 200, Body: string(response), Headers: map[string]string{"content-type": "application/json"}},
			State:    state,
		}, nil
	}

	timestamp := headers["x-lark-request-timestamp"]
	nonce := headers["x-lark-request-nonce"]
	signature := headers["x-lark-signature"]
	if !validTenDigitTimestamp(timestamp) || absMillis(now.UnixMilli()-timestampMillis(timestamp)) > 86_400_000 ||
		nonce == "" || len(nonce) > 256 {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Feishu request identity.")
	}
	signed := append([]byte(timestamp+nonce+sourceSecretsString(source, "encryptKey")), body...)
	digest := sha256.Sum256(signed)
	if !providers.TriggerSameSecret(signature, hex.EncodeToString(digest[:])) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Feishu signature.")
	}
	eventBody, ok := value["event"].(map[string]any)
	if !ok || eventBody == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Missing Feishu event body.")
	}
	if schema, ok := value["schema"]; ok && schema != nil && schema != "2.0" {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Unsupported Feishu event schema.")
	}
	eventType := firstString(nestedString(header, "event_type"), stringValue(eventBody["type"]))
	appID := firstString(nestedString(header, "app_id"), stringValue(eventBody["app_id"]), stringValue(value["app_id"]))
	tenantKey := firstString(nestedString(header, "tenant_key"), stringValue(eventBody["tenant_key"]), stringValue(value["tenant_key"]))
	id := firstString(nestedString(header, "event_id"), stringValue(value["uuid"]))
	if eventType == "im.message.receive_v1" {
		if message, ok := eventBody["message"].(map[string]any); ok {
			if messageID, ok := message["message_id"].(string); ok {
				id = messageID
			}
		}
	}
	if id == "" || len(id) > 256 || !feishuEventPattern.MatchString(eventType) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Missing Feishu event identity.")
	}
	if appID != source.Identity {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Feishu event source does not match.")
	}
	if tenantKey == "" || len(tenantKey) > 256 {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Feishu event tenant.")
	}
	if eventType == "card.action.trigger" || eventType == "app_ticket" {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("This callback is not an asynchronous business event.")
	}
	business := providers.TriggerCloneMap(eventBody)
	delete(business, "token")
	var occurredAt any
	if header != nil {
		if value, ok := header["create_time"].(string); ok {
			occurredAt = value
		}
	}
	if occurredAt == nil {
		if value, ok := value["ts"].(string); ok {
			occurredAt = value
		}
	}
	return contract.TriggerSourceReceiveResult{
		Event: &contract.TriggerSourceEvent{
			ID:   eventType + ":" + id,
			Type: eventType,
			Payload: map[string]any{
				"event":      eventType,
				"deliveryId": id,
				"appId":      source.Identity,
				"tenantKey":  tenantKey,
				"occurredAt": occurredAt,
				"body":       business,
			},
		},
	}, nil
}

func (s *feishuAppBotSource) Matches(config map[string]any, event contract.TriggerSourceEvent) bool {
	eventTypes := sourceStringList(config["eventTypes"])
	if !containsString(eventTypes, event.Type) {
		return false
	}
	body := event.Payload["body"]
	bodyMap, _ := body.(map[string]any)
	if chatIDs := sourceStringList(config["chatIds"]); len(chatIDs) > 0 {
		chatID := ""
		if message, ok := bodyMap["message"].(map[string]any); ok {
			chatID, _ = message["chat_id"].(string)
		}
		if chatID == "" {
			chatID, _ = bodyMap["chat_id"].(string)
		}
		if !containsString(chatIDs, chatID) {
			return false
		}
	}
	if resource, ok := config["resource"].(map[string]any); ok && resource != nil {
		kind, _ := resource["kind"].(string)
		expected, _ := resource["id"].(string)
		var actual string
		switch kind {
		case "document":
			actual, _ = bodyMap["file_token"].(string)
		case "calendar":
			actual, _ = bodyMap["calendar_id"].(string)
		default:
			actual, _ = bodyMap["approval_code"].(string)
		}
		if actual != expected {
			return false
		}
	}
	return true
}

func (s *feishuAppBotSource) Resources(_ contract.TriggerSourceConfiguration, config map[string]any, _ string) ([]contract.TriggerResourceSubscription, error) {
	resourceValue, ok := config["resource"]
	if !ok || resourceValue == nil {
		return []contract.TriggerResourceSubscription{}, nil
	}
	resource, ok := resourceValue.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Feishu resource.")
	}
	kind, _ := resource["kind"].(string)
	id, _ := resource["id"].(string)
	documentType, _ := resource["documentType"].(string)
	if id == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "A Feishu resource ID is required.")
	}
	eventTypes := sourceStringList(config["eventTypes"])
	if kind != feishuResourceKind(eventTypes) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The selected events do not support this resource subscription.")
	}
	escaped := url.PathEscape(id)
	switch kind {
	case "document":
		if !containsString([]string{"doc", "docx", "sheet", "bitable", "file", "folder", "slides"}, documentType) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "A supported document type is required.")
		}
		out := make([]contract.TriggerResourceSubscription, 0, len(eventTypes))
		prefix := "/drive/v1/files/" + escaped
		for _, eventType := range eventTypes {
			query := map[string]string{"file_type": documentType, "event_type": eventType}
			key, _ := json.Marshal([]string{"document", documentType, id, eventType})
			out = append(out, contract.TriggerResourceSubscription{
				Key:         string(key),
				Subscribe:   contract.TriggerResourceCall{Method: http.MethodPost, Endpoint: prefix + "/subscribe", Query: query},
				Unsubscribe: contract.TriggerResourceCall{Method: http.MethodDelete, Endpoint: prefix + "/delete_subscribe", Query: query},
				Inspect:     &contract.TriggerResourceCall{Method: http.MethodGet, Endpoint: prefix + "/get_subscribe", Query: query},
			})
		}
		return out, nil
	case "calendar":
		prefix := "/calendar/v4/calendars/" + escaped + "/events"
		key, _ := json.Marshal([]string{"calendar", id})
		return []contract.TriggerResourceSubscription{{
			Key:         string(key),
			Subscribe:   contract.TriggerResourceCall{Method: http.MethodPost, Endpoint: prefix + "/subscription"},
			Unsubscribe: contract.TriggerResourceCall{Method: http.MethodPost, Endpoint: prefix + "/unsubscription"},
		}}, nil
	case "approval":
		prefix := "/approval/v4/approvals/" + escaped
		key, _ := json.Marshal([]string{"approval", id})
		return []contract.TriggerResourceSubscription{{
			Key:         string(key),
			Subscribe:   contract.TriggerResourceCall{Method: http.MethodPost, Endpoint: prefix + "/subscribe"},
			Unsubscribe: contract.TriggerResourceCall{Method: http.MethodPost, Endpoint: prefix + "/unsubscribe"},
		}}, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported Feishu resource subscription.")
	}
}

func decryptFeishu(raw []byte, encryptKey string) ([]byte, error) {
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	iv := raw[:aes.BlockSize]
	ciphertext := raw[aes.BlockSize:]
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid encrypted Feishu envelope.")
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	pad := int(plain[len(plain)-1])
	if pad <= 0 || pad > aes.BlockSize || pad > len(plain) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid encrypted Feishu envelope.")
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid encrypted Feishu envelope.")
		}
	}
	return plain[:len(plain)-pad], nil
}

func feishuResourceKind(events []string) string {
	if len(events) == 0 {
		return ""
	}
	document, calendar, approval := true, true, true
	for _, event := range events {
		if !strings.HasPrefix(event, "drive.file.") {
			document = false
		}
		if event != "calendar.calendar.event.changed_v4" {
			calendar = false
		}
		switch event {
		case "approval_instance", "approval_task", "approval_cc", "approval":
		default:
			approval = false
		}
	}
	switch {
	case document:
		return "document"
	case calendar:
		return "calendar"
	case approval:
		return "approval"
	default:
		return ""
	}
}

// FeishuAppBotTriggerExecutor handles feishu_app_bot.on_event operations.
type FeishuAppBotTriggerExecutor struct {
	client  *http.Client
	origin  string
	trigger *providers.TriggerExecutor
}

func NewFeishuAppBotTriggerExecutor() *FeishuAppBotTriggerExecutor {
	source := newFeishuAppBotSource()
	executor := &FeishuAppBotTriggerExecutor{client: http.DefaultClient, origin: feishuAppBotOrigin}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "feishu_app_bot",
		TriggerID: "feishu_app_bot.on_event",
		Source:    source,
		Resource:  executor.resource,
		ValidateReceive: func(payload map[string]any) error {
			if event, _ := payload["event"].(string); event == "" {
				return contract.Errorf(contract.ErrInvalidInput, "Invalid Feishu shared event payload.")
			}
			if appID, _ := payload["appId"].(string); appID == "" {
				return contract.Errorf(contract.ErrInvalidInput, "Invalid Feishu shared event payload.")
			}
			if tenantKey, _ := payload["tenantKey"].(string); tenantKey == "" {
				return contract.Errorf(contract.ErrInvalidInput, "Invalid Feishu shared event payload.")
			}
			if occurredAt, ok := payload["occurredAt"]; ok && occurredAt != nil {
				if _, ok := occurredAt.(string); !ok {
					return contract.Errorf(contract.ErrInvalidInput, "Invalid Feishu shared event payload.")
				}
			}
			if body, ok := payload["body"].(map[string]any); !ok || body == nil {
				return contract.Errorf(contract.ErrInvalidInput, "Invalid Feishu shared event payload.")
			}
			return nil
		},
	}
	return executor
}

func (e *FeishuAppBotTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

// ResourceSubscriptions lists the remote Feishu resource subscriptions for a
// trigger configuration.
func (e *FeishuAppBotTriggerExecutor) ResourceSubscriptions(config map[string]any) ([]contract.TriggerResourceSubscription, error) {
	return newFeishuAppBotSource().Resources(contract.TriggerSourceConfiguration{}, config, "")
}

// ExecuteResourceCall performs one subscribe/unsubscribe call against Feishu.
func (e *FeishuAppBotTriggerExecutor) ExecuteResourceCall(ctx context.Context, req contract.TriggerExecuteRequest, call contract.TriggerResourceCall) (map[string]any, error) {
	cred, err := readFeishuAppBotCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	return e.feishuCall(ctx, cred, call)
}

func (e *FeishuAppBotTriggerExecutor) resource(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	config, _ := providers.TriggerMap(req.Input["config"])
	active := true
	if value, ok := req.Input["active"].(bool); ok {
		active = value
	}
	subscriptions, err := newFeishuAppBotSource().Resources(contract.TriggerSourceConfiguration{}, config, "")
	if err != nil {
		return nil, err
	}
	cred, err := readFeishuAppBotCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		call := subscription.Subscribe
		if !active {
			call = subscription.Unsubscribe
		}
		if _, err := e.feishuCall(ctx, cred, call); err != nil {
			return nil, err
		}
		keys = append(keys, subscription.Key)
	}
	if state != nil && state.SaveSubscription != nil {
		if err := state.SaveSubscription(map[string]any{"subscriptions": keys, "active": active}, req.Now); err != nil {
			return nil, err
		}
	}
	return map[string]any{"outcome": "ready", "subscriptions": keys}, nil
}

func (e *FeishuAppBotTriggerExecutor) feishuCall(ctx context.Context, cred feishuAppBotCredential, call contract.TriggerResourceCall) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.origin + "/auth/v3/tenant_access_token/internal",
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json; charset=utf-8", "user-agent": providers.ProviderUserAgent},
		Body:    map[string]any{"app_id": cred.appID, "app_secret": cred.appSecret},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, cred.appSecret)
	}
	var token struct {
		Code              int    `json:"code"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if json.Unmarshal(raw, &token) != nil || token.TenantAccessToken == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Feishu App Bot token request failed with HTTP %d.", status)
	}
	target := e.origin + call.Endpoint
	if len(call.Query) > 0 {
		query := url.Values{}
		for key, value := range call.Query {
			query.Set(key, value)
		}
		target += "?" + query.Encode()
	}
	var bodyReader *bytes.Reader
	if call.Body != nil {
		encoded, _ := json.Marshal(call.Body)
		bodyReader = bytes.NewReader(encoded)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	request, err := http.NewRequestWithContext(ctx, call.Method, target, bodyReader)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Feishu resource request URL is invalid.")
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("content-type", "application/json; charset=utf-8")
	request.Header.Set("authorization", "Bearer "+token.TenantAccessToken)
	request.Header.Set("user-agent", providers.ProviderUserAgent)
	response, err := e.client.Do(request)
	if err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Feishu resource request failed."), cred.appSecret, token.TenantAccessToken)
	}
	defer response.Body.Close()
	var envelope map[string]any
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Feishu returned an invalid response.")
	}
	code, _ := envelope["code"].(float64)
	if response.StatusCode < 200 || response.StatusCode >= 300 || code != 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Feishu rejected the resource subscription (HTTP %d).", response.StatusCode)
	}
	return envelope, nil
}

func sourceEventTypes(input map[string]any) ([]string, error) {
	values, ok := providers.TriggerStringList(input["eventTypes"])
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
	}
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
		}
		seen[value] = true
	}
	return values, nil
}

func sourceSecretsString(source contract.TriggerSourceConfiguration, key string) string {
	text, _ := source.Secrets[key].(string)
	return text
}

func sourceVerifiedAt(state map[string]any) any {
	value, ok := state["verifiedAt"]
	if !ok || !sourceNumber(value) {
		return nil
	}
	millis, _ := providers.TriggerInt64(value)
	return time.UnixMilli(millis).UTC().Format("2006-01-02T15:04:05.000Z")
}

func sourceNumber(value any) bool {
	_, ok := providers.TriggerInt64(value)
	return ok
}

func sourceStringList(value any) []string {
	list, ok := providers.TriggerStringList(value)
	if !ok {
		return nil
	}
	return list
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func nestedString(object map[string]any, key string) string {
	if object == nil {
		return ""
	}
	text, _ := object[key].(string)
	return text
}

func firstString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func validTenDigitTimestamp(value string) bool {
	if len(value) != 10 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func timestampMillis(value string) int64 {
	var millis int64
	for _, r := range value {
		millis = millis*10 + int64(r-'0')
	}
	return millis * 1000
}

func absMillis(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func configString(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return value
}

var _ contract.TriggerExecutor = (*FeishuAppBotTriggerExecutor)(nil)
