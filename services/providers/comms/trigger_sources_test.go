package comms

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services/contract"
)

func feishuEncrypt(t *testing.T, encryptKey string, plaintext []byte) string {
	t.Helper()
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	pad := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append(append([]byte{}, plaintext...), []byte(strings.Repeat(string(rune(pad)), pad))...)
	iv := []byte("0123456789abcdef")
	out := make([]byte, aes.BlockSize+len(padded))
	copy(out, iv)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out[aes.BlockSize:], padded)
	return base64.StdEncoding.EncodeToString(out)
}

// BDD trigger-subscriptions.feature scenario 9
// BDD triggers-files-mcp.feature scenario 7
func TestFeishuSourceChallengeAndEvent(t *testing.T) {
	executor := NewFeishuAppBotTriggerExecutor()
	now := time.Unix(1700000000, 0)
	initialized, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "feishu_app_bot.on_event",
		Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind":                "feishu",
				"version":             float64(1),
				"name":                "Source",
				"connectionId":        "conn",
				"teamId":              nil,
				"verificationToken":   "verify",
				"encryptKey":          "encrypt",
				"eventTypes":          []any{"im.message.receive_v1", "approval_instance"},
				"manageSubscriptions": true,
			},
		},
		ProviderAccountID: "cli_verified",
		Now:               now,
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	initializedMap := initialized.(map[string]any)
	source := initializedMap["source"].(contract.TriggerSourceConfiguration)
	if source.Identity != "cli_verified" {
		t.Fatalf("identity = %q", source.Identity)
	}
	if source.State["projection"] == nil {
		t.Fatalf("missing projection: %+v", source.State)
	}

	source.Secrets = map[string]any{"verificationToken": "verify", "encryptKey": "encrypt"}
	source.State["verifiedAt"] = now.UnixMilli()
	prepared, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "feishu_app_bot.on_event",
		Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "prepare",
			"source": source,
			"config": map[string]any{
				"eventTypes": []any{"approval_instance"},
				"resource":   map[string]any{"kind": "approval", "id": "approval"},
			},
			"endpointUrl": "https://example.com/hook",
		},
		ProviderAccountID: "cli_verified",
		Now:               now,
	})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	subscriptions := prepared.(map[string]any)["subscriptions"].([]contract.TriggerResourceSubscription)
	if len(subscriptions) != 1 || subscriptions[0].Key != `["approval","approval"]` {
		t.Fatalf("subscriptions = %+v", subscriptions)
	}

	challengePlain := []byte(`{"type":"url_verification","challenge":"hello","token":"verify"}`)
	challengeBody := []byte(`{"encrypt":"` + feishuEncrypt(t, "encrypt", challengePlain) + `"}`)
	challengeResult, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "feishu_app_bot.on_event",
		Operation: models.TriggerSource,
		Input: map[string]any{
			"action":    "receive",
			"source":    source,
			"headers":   map[string]any{},
			"rawBody":   base64.StdEncoding.EncodeToString(challengeBody),
			"consumers": []any{},
		},
		ProviderAccountID: "cli_verified",
		Now:               now,
	})
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	challengeResponse := challengeResult.(map[string]any)["response"].(contract.TriggerSourceResponse)
	if challengeResponse.Status != 200 || !strings.Contains(challengeResponse.Body, `"challenge":"hello"`) {
		t.Fatalf("challenge response = %+v", challengeResponse)
	}

	v2ChallengePlain := []byte(`{"schema":"2.0","header":{"event_type":"url_verification","token":"verify"},"event":{"challenge":"hello-v2"}}`)
	v2ChallengeBody := []byte(`{"encrypt":"` + feishuEncrypt(t, "encrypt", v2ChallengePlain) + `"}`)
	v2ChallengeResult, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "feishu_app_bot.on_event",
		Operation: models.TriggerSource,
		Input: map[string]any{
			"action":    "receive",
			"source":    source,
			"headers":   map[string]any{},
			"rawBody":   base64.StdEncoding.EncodeToString(v2ChallengeBody),
			"consumers": []any{},
		},
		ProviderAccountID: "cli_verified",
		Now:               now,
	})
	if err != nil {
		t.Fatalf("v2 challenge: %v", err)
	}
	v2ChallengeResponse := v2ChallengeResult.(map[string]any)["response"].(contract.TriggerSourceResponse)
	if v2ChallengeResponse.Status != 200 || !strings.Contains(v2ChallengeResponse.Body, `"challenge":"hello-v2"`) {
		t.Fatalf("v2 challenge response = %+v", v2ChallengeResponse)
	}

	eventPlain := []byte(`{"schema":"2.0","header":{"event_id":"evt-1","event_type":"im.message.receive_v1","app_id":"cli_verified","tenant_key":"tenant","token":"verify","create_time":"1700000000000"},"event":{"message":{"message_id":"om_1","chat_id":"oc_1","type":"text"}}}`)
	eventBody := []byte(`{"encrypt":"` + feishuEncrypt(t, "encrypt", eventPlain) + `"}`)
	timestamp := strconv.FormatInt(now.Unix(), 10)
	nonce := "nonce"
	digest := sha256.Sum256(append([]byte(timestamp+nonce+"encrypt"), eventBody...))
	signature := hex.EncodeToString(digest[:])
	eventResult, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "feishu_app_bot.on_event",
		Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive",
			"source": source,
			"headers": map[string]any{
				"x-lark-request-timestamp": timestamp,
				"x-lark-request-nonce":     nonce,
				"x-lark-signature":         signature,
			},
			"rawBody": base64.StdEncoding.EncodeToString(eventBody),
			"consumers": []any{
				map[string]any{"id": "trigger-1", "config": map[string]any{"eventTypes": []any{"im.message.receive_v1"}, "chatIds": []any{"oc_1"}}},
			},
		},
		ProviderAccountID: "cli_verified",
		Now:               now,
	})
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	event := eventResult.(map[string]any)["event"].(map[string]any)
	if event["id"] != "im.message.receive_v1:om_1" || event["type"] != "im.message.receive_v1" {
		t.Fatalf("event = %+v", event)
	}
	matches := event["matches"].([]string)
	if len(matches) != 1 || matches[0] != "trigger-1" {
		t.Fatalf("matches = %+v", matches)
	}

	badResult, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "feishu_app_bot.on_event",
		Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive",
			"source": source,
			"headers": map[string]any{
				"x-lark-request-timestamp": timestamp,
				"x-lark-request-nonce":     nonce,
				"x-lark-signature":         "deadbeef",
			},
			"rawBody": base64.StdEncoding.EncodeToString(eventBody),
		},
		ProviderAccountID: "cli_verified",
		Now:               now,
	})
	if err != nil {
		t.Fatalf("bad signature returned error: %v", err)
	}
	if badResult.(map[string]any)["response"].(contract.TriggerSourceResponse).Status != 401 {
		t.Fatalf("bad signature result = %+v", badResult)
	}
}

// Seven shared sources own their normalized receive payload conventions.
func TestSharedSourceReceivePayloadConventions(t *testing.T) {
	valid := func(extra map[string]any) map[string]any {
		payload := map[string]any{"deliveryId": "d1", "body": map[string]any{"id": "1"}}
		for key, value := range extra {
			payload[key] = value
		}
		return payload
	}
	feishuPayload := valid(map[string]any{
		"event": "im.message.receive_v1", "appId": "cli_verified", "tenantKey": "tenant",
	})
	cases := []struct {
		name    string
		execute func(context.Context, contract.TriggerExecuteRequest) (any, error)
		valid   map[string]any
		invalid map[string]any
		errMsg  string
	}{
		{
			name:    "feishu",
			execute: NewFeishuAppBotTriggerExecutor().Execute,
			valid:   feishuPayload,
			invalid: func() map[string]any {
				p := map[string]any{}
				for k, v := range feishuPayload {
					p[k] = v
				}
				delete(p, "tenantKey")
				return p
			}(),
			errMsg: "Invalid Feishu shared event payload.",
		},
		{
			name:    "slack",
			execute: NewSlackBotTriggerExecutor().Execute,
			valid:   valid(map[string]any{"event": "message.im"}),
			invalid: valid(map[string]any{"body": "not-an-object"}),
			errMsg:  "Invalid shared slack event.",
		},
		{
			name:    "zoom",
			execute: NewZoomTriggerExecutor().Execute,
			valid:   valid(map[string]any{"event": "recording.completed"}),
			invalid: valid(map[string]any{"deliveryId": ""}),
			errMsg:  "Invalid shared zoom event.",
		},
		{
			name:    "intercom",
			execute: NewIntercomTriggerExecutor().Execute,
			valid:   valid(map[string]any{"event": "conversation.replied"}),
			invalid: map[string]any{"deliveryId": "d1"},
			errMsg:  "Invalid shared intercom event.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := tc.execute(context.Background(), contract.TriggerExecuteRequest{
				Operation: models.TriggerReceive,
				Input:     map[string]any{"payload": tc.valid},
			})
			if err != nil {
				t.Fatalf("valid receive: %v", err)
			}
			outcome := ok.(map[string]any)
			if outcome["outcome"] != "event" || outcome["dedupeKey"] != "d1" {
				t.Fatalf("outcome = %+v", outcome)
			}
			_, err = tc.execute(context.Background(), contract.TriggerExecuteRequest{
				Operation: models.TriggerReceive,
				Input:     map[string]any{"payload": tc.invalid},
			})
			if err == nil || !strings.Contains(err.Error(), tc.errMsg) {
				t.Fatalf("invalid receive error = %v, want %q", err, tc.errMsg)
			}
		})
	}
}

func slackSign(secret string, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("v0:%s:%s", timestamp, string(body))))
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

func TestSlackSourceChallengeAndEvent(t *testing.T) {
	executor := NewSlackBotTriggerExecutor()
	now := time.Unix(1700000000, 0)
	initialized, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "slackbot.on_event",
		Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind":          "slack",
				"version":       float64(1),
				"name":          "Source",
				"connectionId":  "conn",
				"teamId":        nil,
				"appId":         "A123",
				"workspaceId":   "T123",
				"signingSecret": "secret",
				"eventTypes":    []any{"app_mention", "message.im"},
			},
		},
		ProviderAccountID: "U123",
		Now:               now,
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	source := initialized.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	source.Secrets = map[string]any{"signingSecret": "secret"}
	timestamp := strconv.FormatInt(now.Unix(), 10)

	challengeBody := []byte(`{"type":"url_verification","challenge":"abc"}`)
	challenge, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "slackbot.on_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"x-slack-request-timestamp": timestamp, "x-slack-signature": slackSign("secret", timestamp, challengeBody)},
			"rawBody": base64.StdEncoding.EncodeToString(challengeBody),
		},
		ProviderAccountID: "U123", Now: now,
	})
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	if response := challenge.(map[string]any)["response"].(contract.TriggerSourceResponse); response.Status != 200 || !strings.Contains(response.Body, `"challenge":"abc"`) {
		t.Fatalf("challenge response = %+v", response)
	}

	eventBody := []byte(`{"type":"event_callback","api_app_id":"A123","team_id":"T123","event_id":"Ev1","authorizations":[{"is_bot":true,"user_id":"U123","team_id":"T123"}],"event":{"type":"app_mention","user":"U999","text":"hello","channel":"C1","ts":"1.2"}}`)
	eventResult, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "slackbot.on_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"x-slack-request-timestamp": timestamp, "x-slack-signature": slackSign("secret", timestamp, eventBody)},
			"rawBody": base64.StdEncoding.EncodeToString(eventBody),
		},
		ProviderAccountID: "U123", Now: now,
	})
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	event := eventResult.(map[string]any)["event"].(map[string]any)
	if event["id"] != "Ev1" || event["type"] != "app_mention" {
		t.Fatalf("event = %+v", event)
	}

	bad, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "slackbot.on_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"x-slack-request-timestamp": timestamp, "x-slack-signature": "v0=deadbeef"},
			"rawBody": base64.StdEncoding.EncodeToString(eventBody),
		},
		ProviderAccountID: "U123", Now: now,
	})
	if err != nil || bad.(map[string]any)["response"].(contract.TriggerSourceResponse).Status != 401 {
		t.Fatalf("bad signature = %+v, err=%v", bad, err)
	}

	duplicateHeaders, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "slackbot.on_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{
				"X-Slack-Request-Timestamp": timestamp,
				"x-slack-request-timestamp": timestamp,
				"x-slack-signature":         slackSign("secret", timestamp, eventBody),
			},
			"rawBody": base64.StdEncoding.EncodeToString(eventBody),
		},
		ProviderAccountID: "U123", Now: now,
	})
	if err == nil {
		t.Fatalf("duplicate headers = %+v, want invalid_input", duplicateHeaders)
	}
}

func TestZoomSourceValidationAndRecordingEvent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.URL.Path != "/users/me" || r.Header.Get("authorization") != "Bearer zoom-token" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"id":"user","account_id":"zacc"}`))
	}))
	defer server.Close()
	executor := NewZoomTriggerExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	now := time.Unix(1700000000, 0)
	credentials := `{"accessToken":"zoom-token","tokenType":"Bearer"}`
	initialized, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "zoom.on_recording_ready", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind": "zoom", "version": float64(1), "name": "Source", "connectionId": "conn",
				"teamId": nil, "appId": "app", "signingSecret": "secret",
				"eventTypes": []any{"recording.completed"},
			},
		},
		ProviderAccountID: "acct", Credentials: credentials, Now: now,
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	source := initialized.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	source.Secrets = map[string]any{"signingSecret": "secret"}
	source.Config["zoomAccountId"] = "zacc"
	source.Config["userId"] = "user"
	timestamp := strconv.FormatInt(now.Unix(), 10)

	validationBody := []byte(`{"event":"endpoint.url_validation","payload":{"plainToken":"plain"}}`)
	validation, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "zoom.on_recording_ready", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"x-zm-request-timestamp": timestamp, "x-zm-signature": slackSign("secret", timestamp, validationBody)},
			"rawBody": base64.StdEncoding.EncodeToString(validationBody),
		},
		ProviderAccountID: "acct", Now: now,
	})
	if err != nil {
		t.Fatalf("validation: %v", err)
	}
	response := validation.(map[string]any)["response"].(contract.TriggerSourceResponse)
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte("plain"))
	if !strings.Contains(response.Body, hex.EncodeToString(mac.Sum(nil))) {
		t.Fatalf("validation body = %s", response.Body)
	}

	recordingBody := []byte(`{"event":"recording.completed","payload":{"account_id":"zacc","object":{"uuid":"uuid-1","host_id":"user","recording_files":[{"status":"completed","id":"f1"},{"status":"processing","id":"f2"}]}}}`)
	recording, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "zoom.on_recording_ready", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"x-zm-request-timestamp": timestamp, "x-zm-signature": slackSign("secret", timestamp, recordingBody)},
			"rawBody": base64.StdEncoding.EncodeToString(recordingBody),
		},
		ProviderAccountID: "acct", Now: now,
	})
	if err != nil {
		t.Fatalf("recording: %v", err)
	}
	event := recording.(map[string]any)["event"].(map[string]any)
	if event["id"] != "uuid-1" || event["type"] != "recording.completed" {
		t.Fatalf("event = %+v", event)
	}
	body := event["payload"].(map[string]any)["body"].(map[string]any)
	files := body["recording_files"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["id"] != "f1" {
		t.Fatalf("recording files = %+v", files)
	}
}

func TestIntercomSourceSignatureAndEvent(t *testing.T) {
	executor := NewIntercomTriggerExecutor()
	now := time.Unix(1700000000, 0)
	initialized, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "intercom.on_conversation_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "initialize",
			"input": map[string]any{
				"kind": "intercom", "version": float64(1), "name": "Source", "connectionId": "conn",
				"teamId": nil, "appId": "app", "signingSecret": "secret",
				"eventTypes": []any{"ticket.created"},
			},
		},
		ProviderAccountID: "ws1:admin1", Now: now,
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	source := initialized.(map[string]any)["source"].(contract.TriggerSourceConfiguration)
	source.Secrets = map[string]any{"signingSecret": "secret"}
	sign := func(body []byte) string {
		mac := hmac.New(sha1.New, []byte("secret"))
		mac.Write(body)
		return "sha1=" + hex.EncodeToString(mac.Sum(nil))
	}

	pingBody := []byte(`{"type":"notification_event","app_id":"ws1","topic":"ping"}`)
	ping, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "intercom.on_conversation_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"x-hub-signature": sign(pingBody)},
			"rawBody": base64.StdEncoding.EncodeToString(pingBody),
		},
		ProviderAccountID: "ws1:admin1", Now: now,
	})
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	state := ping.(map[string]any)["source"].(contract.TriggerSourceConfiguration).State
	if state["verifiedAt"] == nil {
		t.Fatalf("ping did not verify source: %+v", state)
	}

	eventBody := []byte(`{"type":"notification_event","app_id":"ws1","topic":"ticket.created","id":"n1","data":{"item":{"id":"item1"}}}`)
	eventResult, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "intercom.on_conversation_event", Operation: models.TriggerSource,
		Input: map[string]any{
			"action": "receive", "source": source,
			"headers": map[string]any{"x-hub-signature": sign(eventBody)},
			"rawBody": base64.StdEncoding.EncodeToString(eventBody),
		},
		ProviderAccountID: "ws1:admin1", Now: now,
	})
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	event := eventResult.(map[string]any)["event"].(map[string]any)
	if event["id"] != "n1" || event["type"] != "ticket.created" {
		t.Fatalf("event = %+v", event)
	}
	if payload := event["payload"].(map[string]any); payload["workspaceId"] != "ws1" || payload["objectId"] != "item1" {
		t.Fatalf("payload = %+v", payload)
	}
}
